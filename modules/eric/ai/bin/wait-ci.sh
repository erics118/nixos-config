#!/usr/bin/env bash
# wait for every github actions run of a commit in the current repo, then print each result
# usage: wait-ci.sh [COMMIT [MINUTES]]   defaults: HEAD, 120
# exits 0 when all passed, 1 when any failed, 2 when no run appeared in 5 minutes or time ran out
set -euo pipefail

# gh matches only the full hash
sha=$(git rev-parse --verify "${1:-HEAD}^{commit}")
minutes=${2:-120}
interval=${WAIT_CI_INTERVAL:-15}

seen=''
while :; do
  # a failed call, such as a network drop, counts as no news
  runs=$(gh run list --commit "$sha" --json databaseId,workflowName,status,conclusion,url) || runs='[]'
  [[ $runs == '[]' ]] || seen=1
  jq -e 'length > 0 and all(.status == "completed")' <<<"$runs" >/dev/null && break
  if [[ -z $seen ]] && ((SECONDS >= 300)); then
    echo "wait-ci: no run for $sha after 5 minutes. is it pushed?" >&2
    exit 2
  fi
  if ((SECONDS >= minutes * 60)); then
    echo "wait-ci: still running after $minutes minutes: $(jq -r 'map(select(.status != "completed").url) | join(" ")' <<<"$runs")" >&2
    exit 2
  fi
  sleep "$interval"
done

jq -r '.[] | "\(.conclusion) \(.workflowName) \(.url)"' <<<"$runs"
failed=$(jq -r '.[] | select(.conclusion | IN("success", "skipped", "neutral") | not) | .databaseId' <<<"$runs")
[[ -n $failed ]] || exit 0
for id in $failed; do
  # shellcheck disable=SC2016
  gh run view "$id" --json jobs --jq '.jobs[] | select(.conclusion == "failure") | .name as $job
    | .steps[] | select(.conclusion == "failure") | "  failed: \($job) / \(.name)"'
  echo "  log: gh run view $id --log-failed"
done
exit 1
