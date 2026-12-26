// run inside a logged-in canvas or gradescope tab, then: courseExport.start([ids])
// GET requests only. saves one <site>-<id>.coursebundle per course to the browser's downloads
// bundle: one line of json (course, files with size, skipped), then every file's bytes in order
(() => {
  const MAX = 300e6;
  const S = (window.courseExport = { state: "idle", log: [], done: [] });
  const json = { headers: { Accept: "application/json" } };
  const safe = (s) =>
    String(s)
      .replace(/[\/\\:\0-\x1f]/g, "_")
      .trim()
      .slice(0, 150) || "untitled";
  // signed urls work without a login, so their query strings never reach disk
  const clean = (o) =>
    JSON.stringify(
      o,
      (k, v) =>
        typeof v === "string"
          ? v
              .replace(/(https?:\/\/[^\s"'<>?]+)\?[^\s"'<>]*/g, (m, u) =>
                /verifier|token|signature|amz/i.test(m) ? u : m,
              )
              .replace(
                /([?&;])(verifier|token|access_token)=[^&"'\s<>]*/g,
                "$1",
              )
          : v,
      1,
    );
  const get = async (u, opt) => {
    for (const wait of [2, 10, 30, 0]) {
      const r = await fetch(u, opt);
      if (r.ok || !wait || !(r.status === 429 || r.status >= 500)) return r;
      await new Promise((f) => setTimeout(f, wait * 1000));
    }
  };
  const all = async (u) => {
    let out = [];
    while (u) {
      const r = await get(u, json);
      if (!r.ok) return Object.assign(out, { error: r.status });
      out = out.concat(await r.json());
      u = ((r.headers.get("Link") || "").match(/<([^>]+)>;\s*rel="next"/) ||
        [])[1];
    }
    return out;
  };
  const one = async (u) => {
    const r = await get(u, json);
    return r.ok ? r.json() : { error: r.status };
  };

  const save = (name, course, files, skipped) => {
    const head = JSON.stringify({
      course,
      files: files.map(({ blob, ...f }) => ({ ...f, size: blob.size })),
      skipped,
    });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(
      new Blob([head + "\n", ...files.map((f) => f.blob)]),
    );
    a.download = name;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 600000);
  };

  const canvas = async (id, records) => {
    const api = `/api/v1/courses/${id}`,
      files = [],
      skipped = [];
    const text = (path, o) => files.push({ path, blob: new Blob([clean(o)]) });
    // total_scores puts the grades in course.enrollments, even for a finished course
    const course = await one(
      `${api}?include[]=syllabus_body&include[]=term&include[]=total_scores`,
    );
    if (course.error) throw Error(`course ${id}: http ${course.error}`);
    const data = { course };
    const lists = {
      modules: "modules?per_page=100",
      assignments: "assignments?per_page=100",
      pages: "pages?per_page=100",
      announcements: "discussion_topics?only_announcements=true&per_page=100",
      discussions: "discussion_topics?per_page=100",
      files: "files?per_page=100",
      folders: "folders?per_page=100",
      quizzes: "quizzes?per_page=100",
      assignment_groups: "assignment_groups?per_page=100",
      tabs: "tabs?per_page=100",
      submissions:
        "students/submissions?student_ids[]=self&per_page=100&include[]=submission_comments&include[]=rubric_assessment&include[]=assignment",
    };
    for (const [k, u] of Object.entries(lists)) {
      data[k] = await all(`${api}/${u}`);
      if (data[k].error)
        skipped.push({ what: k, why: `http ${data[k].error}` });
    }
    for (const m of data.modules)
      m.items = await all(
        `${api}/modules/${m.id}/items?per_page=100&include[]=content_details`,
      );
    const slugs = new Set(data.pages.map((p) => p.url));
    for (const m of data.modules)
      for (const i of m.items) if (i.page_url) slugs.add(i.page_url);
    data.pages = [];
    for (const s of slugs)
      data.pages.push(await one(`${api}/pages/${encodeURIComponent(s)}`));
    data.front_page = await one(`${api}/front_page`);
    data.replies = {};
    for (const t of [...data.announcements, ...data.discussions])
      if (t.discussion_subentry_count)
        data.replies[t.id] = await one(`${api}/discussion_topics/${t.id}/view`);
    data.conversations = [];
    for (const scope of ["inbox", "sent", "archived"])
      for (const c of await all(
        `/api/v1/conversations?scope=${scope}&per_page=100&filter[]=course_${id}`,
      ))
        // a plain fetch would mark the message as read
        data.conversations.push(
          await one(`/api/v1/conversations/${c.id}?auto_mark_as_read=false`),
        );
    for (const k of Object.keys(data)) text(`canvas/${k}.json`, data[k]);

    // wanted: file id -> places that point at it
    const wanted = new Map();
    const want = (fid, where) =>
      wanted.set(String(fid), [
        ...new Set([...(wanted.get(String(fid)) || []), where]),
      ]);
    const scan = (o, where) => {
      for (const m of JSON.stringify(o || "").matchAll(/\/files\/(\d+)/g))
        want(m[1], where);
    };
    const folder = Object.fromEntries(
      data.folders.map((f) => [f.id, f.full_name]),
    );
    for (const f of data.files)
      want(f.id, `files: ${folder[f.folder_id] || ""}`);
    for (const m of data.modules)
      for (const i of m.items)
        if (i.type === "File") want(i.content_id, `module: ${m.name}`);
    for (const p of data.pages) scan(p.body, `page: ${p.title}`);
    for (const a of data.assignments)
      scan(a.description, `assignment: ${a.name}`);
    for (const t of data.announcements)
      scan([t.message, t.attachments], `announcement: ${t.title}`);
    for (const t of data.discussions)
      scan([t.message, t.attachments], `discussion: ${t.title}`);
    scan(course.syllabus_body, "syllabus");
    scan(data.front_page.body, "front page");

    const pull = async (path, f, where) => {
      if (
        /^video\//.test(f["content-type"]) ||
        /\.(mp4|mov|m4v|webm|avi|mkv|wmv)$/i.test(path)
      )
        return skipped.push({ what: path, where, why: "video" });
      if (!f.url)
        return skipped.push({
          what: path,
          where,
          why: f.error ? `http ${f.error}` : "locked, no url",
        });
      if (f.size > MAX)
        return skipped.push({
          what: path,
          where,
          why: `${f.size} bytes, over the limit`,
        });
      try {
        const r = await get(f.url);
        if (!r.ok) throw Error(`http ${r.status}`);
        files.push({
          path,
          where,
          modified: f.updated_at || f.modified_at,
          blob: await r.blob(),
        });
      } catch (e) {
        skipped.push({ what: path, where, why: String(e) });
      }
    };
    for (const [fid, where] of records ? [] : wanted) {
      let f = await one(`${api}/files/${fid}`);
      if (f.error) f = await one(`/api/v1/files/${fid}`);
      await pull(`files/${fid}-${safe(f.display_name || "unknown")}`, f, where);
    }
    for (const s of records ? [] : data.submissions) {
      const dir = `submissions/${safe((s.assignment || {}).name || s.assignment_id)}`;
      for (const f of s.attachments || [])
        await pull(`${dir}/${f.id}-${safe(f.display_name)}`, f, ["submitted"]);
      for (const c of s.submission_comments || [])
        for (const f of c.attachments || [])
          await pull(`${dir}/feedback-${f.id}-${safe(f.display_name)}`, f, [
            "feedback",
          ]);
    }
    return {
      course: {
        site: "canvas",
        id,
        name: course.name,
        term: (course.term || {}).name,
      },
      files,
      skipped,
    };
  };

  const page = async (u) =>
    new DOMParser().parseFromString(await (await get(u)).text(), "text/html");
  const gradescope = async (id, records) => {
    const d = await page(`/courses/${id}`),
      files = [],
      skipped = [];
    const name = (
      d.querySelector(".courseHeader--title") || d.querySelector("h1")
    ).textContent.trim();
    const rows = [...d.querySelectorAll("#assignments-student-table tbody tr")];
    const cells = (r) =>
      [...r.cells].map((c) => c.textContent.replace(/\s+/g, " ").trim());
    files.push({
      path: "scores.json",
      blob: new Blob([JSON.stringify(rows.map(cells), null, 1)]),
    });
    for (const row of records ? [] : rows) {
      const title = row.querySelector("th").textContent.trim(),
        a = row.querySelector('a[href*="/submissions/"]');
      if (!a) {
        skipped.push({ what: title, why: "no submission link" });
        continue;
      }
      const url = a.getAttribute("href").split("?")[0],
        dir = safe(title);
      const el = (await page(url)).querySelector(
        '[data-react-class="AssignmentSubmissionViewer"]',
      );
      if (el)
        files.push({
          path: `${dir}/viewer.json`,
          blob: new Blob([
            clean(JSON.parse(el.getAttribute("data-react-props"))),
          ]),
        });
      const before = files.length;
      for (const [ext, out] of [
        ["pdf", "graded.pdf"],
        ["zip", "submitted.zip"],
      ]) {
        const r = await get(`${url}.${ext}`);
        const blob = r.ok ? await r.blob() : null;
        if (blob && blob.type.includes(ext))
          files.push({ path: `${dir}/${out}`, blob });
      }
      if (files.length === before)
        skipped.push({
          what: title,
          why: el
            ? "no pdf or zip, answers are in viewer.json"
            : "gradescope no longer opens this submission",
        });
    }
    return { course: { site: "gradescope", id, name }, files, skipped };
  };

  // records: true saves the site's records, without the course files
  S.start = (ids, { records = false } = {}) => {
    const site = location.hostname.includes("gradescope") ? gradescope : canvas;
    const queue = [...ids];
    const lane = async () => {
      while (queue.length) {
        const id = queue.shift();
        try {
          const { course, files, skipped } = await site(id, records);
          save(`${course.site}-${id}.coursebundle`, course, files, skipped);
          S.done.push(
            `${id} ${course.name}: ${files.length} files, ${skipped.length} skipped`,
          );
        } catch (e) {
          S.log.push(`FAIL ${id}: ${e}`);
        }
      }
    };
    S.state = "running";
    Promise.all([lane(), lane(), lane()]).then(() => (S.state = "finished"));
    return `started ${ids.length}`;
  };
  S.status = () => [S.state, ...S.done, ...S.log];
})();
