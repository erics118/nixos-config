local wezterm = require("wezterm")
local keys = require("keys")
local act = wezterm.action

-- each alert's colour, catppuccin mocha red, peach, green and blue as tmux's @session-alert has them
-- (see tmux/alerts.conf), and the nerd font glyph its tab shows
local alerts = {
    fail = { colour = "#f38ba8", glyph = "\u{f057}" },
    bell = { colour = "#fab387", glyph = "\u{f0f3}" },
    ok = { colour = "#a6e3a1", glyph = "\u{f058}" },
    activity = { colour = "#89b4fa", glyph = "\u{f111}" },
}

local M = {}

-- default configuration
local config = {
    position = "bottom",
    max_width = 50,
    indicator = {
        leader = {
            enabled = true,
            off = " ",
            on = " ",
        },
        mode = {
            enabled = true,
            names = {
                copy_mode = "VISUAL",
                search_mode = "SEARCH",
            },
        },
    },
    tabs = {
        numerals = "arabic",
        pane_count = "superscript",
        tab_format = {
            active = "{tab_index}: {tab_title}{pane_count}",
            inactive = "{tab_index}: {tab_title}{pane_count}",
        },
    },
}

-- nested tables merge key by key, anything else replaces
local function merge(base, over)
    for k, v in pairs(over) do
        if type(v) == "table" and type(base[k]) == "table" then
            merge(base[k], v)
        else
            base[k] = v
        end
    end
    return base
end

-- conforming to https://github.com/wez/wezterm/commit/e4ae8a844d8feaa43e1de34c5cc8b4f07ce525dd
-- exporting an apply_to_config function, which sets the tab bar options on the config
M.apply_to_config = function(c, opts)
    merge(config, opts or {})

    -- set wezterm config options according to the merged config
    c.use_fancy_tab_bar = true
    c.tab_bar_at_bottom = config.position == "bottom"
    c.tab_max_width = config.max_width
    c.show_new_tab_button_in_tab_bar = false
    c.show_close_tab_button_in_tabs = false
end

-- digits 0-9 in each pane_count style
local digit_styles = {
    superscript = { "⁰", "¹", "²", "³", "⁴", "⁵", "⁶", "⁷", "⁸", "⁹" },
    subscript = { "₀", "₁", "₂", "₃", "₄", "₅", "₆", "₇", "₈", "₉" },
}

local function styled_number(number, style)
    return (tostring(number):gsub("%d", function(d)
        return digit_styles[style][tonumber(d) + 1]
    end))
end

local roman_numerals = { "Ⅰ", "Ⅱ", "Ⅲ", "Ⅳ", "Ⅴ", "Ⅵ", "Ⅶ", "Ⅷ", "Ⅸ", "Ⅹ", "Ⅺ", "Ⅻ" }

-- a bell in a background tab marks it until the tab is next shown
wezterm.on("bell", function(window, pane)
    local tab = pane:tab()
    if tab and tab:tab_id() ~= window:active_tab():tab_id() then
        wezterm.GLOBAL["bell_tab_" .. tab:tab_id()] = true
    end
end)

-- mosh prepends [mosh] to the title
local function strip_mosh(title)
    return (title:gsub("^%[mosh[^%]]*%]%s*", ""))
end

-- this machine as tmux's #{host_short} names it
local local_host = wezterm.hostname():match("^[^.]*")

-- tmux's title is host:session: window after its markers (see tmux/main.conf), and the markers hold no ":".
-- returns the session, the host or nil for this machine, the window, and whether tmux tagged it with a host.
-- a title tmux did not set returns nil
local function split_tmux_title(title)
    local head, window_name = title:match("^(.-): (.*)$")
    if not head then
        return nil
    end
    local host, session = head:match("^(.-):(.*)$")
    if not host then
        return head, nil, window_name, false
    end
    return session, host ~= local_host and host or nil, window_name, true
end

-- a tmux title as session@host: window, the way it reads in the tabline
function M.display_title(title)
    local session, host, window_name = split_tmux_title(title)
    if not session then
        return title
    end
    return session .. (host and "@" .. host or "") .. ": " .. window_name
end

-- tmux's alert marker as an alert kind, or nil, and the title without it.
-- tmux prefixes its title with ✗, ‼, ✓ or • while any of its windows is flagged (see tmux/main.conf)
local function title_marker(title)
    for marker, kind in pairs({ ["✗ "] = "fail", ["‼ "] = "bell", ["✓ "] = "ok", ["• "] = "activity" }) do
        if title:sub(1, #marker) == marker then
            return kind, title:sub(#marker + 1)
        end
    end
    return nil, title
end

-- a tab's alert (see alerts), or nil, and its title without tmux's marker.
-- tmux's flags last until that tmux window is visited, so the alert survives switching tabs.
-- the active tab keeps only tmux's, which then comes from the session's other windows
local function tab_alert(tab_id, title, is_active)
    local tmux_alert
    tmux_alert, title = title_marker(title)
    local bell_key = "bell_tab_" .. tab_id
    if is_active then
        wezterm.GLOBAL[bell_key] = nil
        return tmux_alert, title
    elseif tmux_alert == "fail" then
        return "fail", title
    elseif wezterm.GLOBAL[bell_key] or tmux_alert == "bell" then
        return "bell", title
    elseif tmux_alert then
        return tmux_alert, title
    end
    -- tmux marks its own new output in the title, while this check counts a spinner redraw too
    for _, p in ipairs(wezterm.mux.get_tab(tab_id):panes()) do
        if p:has_unseen_output() then
            local info = p:get_foreground_process_info()
            if not (info and keys.runs_tmux(info)) then
                return "activity", title
            end
        end
    end
    return nil, title
end

-- custom tab bar
wezterm.on("format-tab-title", function(tab, _, _, conf, hover, max_width)
    -- the fancy tab bar fills each tab with the title's first background.
    -- catppuccin mocha surface0 marks the active tab, half of it a hovered one, and the rest stay clear
    local bg = "rgba(0, 0, 0, 0)"
    if tab.is_active then
        bg = "#313244"
    elseif hover then
        bg = "rgba(49, 50, 68, 0.5)"
    end
    -- catppuccin mocha subtext0 dims the inactive titles
    local fg = tab.is_active and conf.resolved_palette.foreground or "#a6adc8"

    -- now we format the tab string

    -- a lone pane shows no count
    local pane_count = ""
    if config.tabs.pane_count then
        local n = #wezterm.mux.get_tab(tab.tab_id):panes()
        pane_count = styled_number(n == 1 and "" or n, config.tabs.pane_count)
    end

    local index_i = config.tabs.numerals == "roman" and roman_numerals[tab.tab_index + 1] or tab.tab_index + 1

    local title = tab.is_active and config.tabs.tab_format.active or config.tabs.tab_format.inactive

    local workspace = wezterm.mux.get_active_workspace()

    -- replace placeholders
    title = title:gsub("{tab_index}", index_i)
    -- function replacements, since a "%" in a title is special in a gsub replacement string
    title = title:gsub("{workspace}", function()
        return workspace
    end)

    local alert, tab_title = tab_alert(tab.tab_id, strip_mosh(tab.active_pane.title), tab.is_active)

    -- then tmux's window count as [N] when it has more than one, shown in place of the pane count
    local tmux_windows = tab_title:match("^%[(%d+)%] ")
    if tmux_windows then
        tab_title = tab_title:sub(#tmux_windows + 4)
        if config.tabs.pane_count then
            pane_count = " (" .. tmux_windows .. ")"
        end
    end
    tab_title = M.display_title(tab_title)
    title = title:gsub("{pane_count}", pane_count)

    -- a tab's alert shows as its glyph before the title, in the alert's colour
    local icon = ""
    if alert and alerts[alert] then
        icon = alerts[alert].glyph .. " "
    end

    -- columns besides the title: the format minus the 11 of "{tab_title}", plus 2 for the padding spaces and the icon
    local filler_width = wezterm.column_width(title) - 11 + 2 + wezterm.column_width(icon)
    if (wezterm.column_width(tab_title) + filler_width) > max_width then
        -- 1 for ellipsis
        -- floored at 0, since truncate_right errors on a negative width when a tab is narrower than its fixed parts
        local new_title_width = math.max(0, max_width - filler_width - 1)
        tab_title = wezterm.truncate_right(tab_title, new_title_width) .. "…"
    end

    title = title:gsub("{tab_title}", function()
        return tab_title
    end)

    title = " " .. title .. " "

    local res = { { Background = { Color = bg } }, { Foreground = { Color = fg } } }

    if icon ~= "" then
        table.insert(res, { Foreground = { Color = alerts[alert].colour } })
        table.insert(res, { Text = " " .. icon })
        table.insert(res, { Foreground = { Color = fg } })
        title = title:sub(2)
    end
    table.insert(res, { Text = title })

    return res
end)

-- the session a pane shows and its host, nil for this machine, or nil outside tmux.
-- it comes from the title tmux sets on every host
local function pane_session(pane)
    local _, title = title_marker(strip_mosh(pane:get_title()))
    local session, host, _, tagged = split_tmux_title((title:gsub("^%[%d+%] ", "")))
    if tagged then
        return session, host
    end
end

-- the pane that shows this machine's session, in any tab or window, and its window.
-- it checks every pane, as sesh-pick does before handing a pick here, so a session in an inactive split is still found
local function find_session(name)
    for _, mux_window in ipairs(wezterm.mux.all_windows()) do
        for _, tab in ipairs(mux_window:tabs()) do
            for _, pane in ipairs(tab:panes()) do
                -- a pane closing mid-search raises
                local ok, session, host = pcall(pane_session, pane)
                if ok and session == name and not host then
                    return pane, mux_window
                end
            end
        end
    end
end

-- a session goes to the tab that shows it, or opens in a new tab, so each tab keeps one session.
-- target is what t connects to
local function open_project(window, pane, name, target)
    local found, mux_window = find_session(name)
    if found then
        found:activate()
        -- a window in another workspace has no gui window
        local gui = mux_window:gui_window()
        if gui then
            gui:focus()
        end
        return
    end
    -- SESH_PICK_IN_PLACE makes sesh-pick connect here instead of handing the pick back (see sesh/sesh-pick.sh go)
    local args = { "zsh", "-lc", 'SESH_PICK_IN_PLACE=1 t "$1"; exec zsh -l', "_", target }
    window:perform_action(act.SpawnCommandInNewTab({ domain = "DefaultDomain", args = args }), pane)
end

-- sesh-pick hands a local pick here as name, target and a nonce (see sesh/sesh-pick.sh)
wezterm.on("user-var-changed", function(window, pane, var, value)
    if var == "open_project" then
        local name, target = value:match("^(.-)\t([^\t]*)")
        if name then
            open_project(window, pane, name, target)
        end
    end
end)

wezterm.on("update-status", function(window)
    local leader_cfg, mode_cfg = config.indicator.leader, config.indicator.mode
    local active_kt = window:active_key_table() ~= nil
    local show = leader_cfg.enabled or (active_kt and mode_cfg.enabled)

    if not show then
        window:set_left_status("")
        return
    end

    local present, conf = pcall(window.effective_config, window)
    if not present then
        return
    end

    local palette = conf.resolved_palette

    local leader = ""
    if leader_cfg.enabled then
        local leader_text = window:leader_is_active() and leader_cfg.on or leader_cfg.off
        leader = wezterm.format({
            { Foreground = { Color = palette.ansi[5] } },
            { Text = " " .. leader_text .. " " },
        })
    end

    local mode = ""
    if mode_cfg.enabled then
        local mode_text = mode_cfg.names[window:active_key_table()] or ""
        mode = wezterm.format({
            { Foreground = { Color = palette.ansi[5] } },
            { Attribute = { Intensity = "Bold" } },
            { Text = mode_text },
            "ResetAttributes",
        })
    end

    -- the leader sits on the outer edge of the bar
    window:set_left_status(leader .. mode)
end)

return M
