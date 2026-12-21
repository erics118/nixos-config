-- the cli comes from the tailscale app, outside launchd's PATH
local cli = "/usr/local/bin/tailscale"
local status_command = cli .. " status --json --peers=false"

-- any cli call wakes a stopped tunnel and can save it as off, so polls check macos first
-- https://github.com/tailscale/tailscale/issues/21825
local tunnel_up = "scutil --nc list | grep -q '(Connected).*io.tailscale.ipn.macsys'"

-- the logo's dots fill 0.73 of its canvas and carry little ink
-- 19 makes the grid about 14pt, between the 12.5pt height and 16.5pt width of the 15pt wifi glyph
local logo_size = 19

-- the bar shows these short names in place of the tailnet, keyed by `tailscale switch --list` tailnet
local short_names = {
    ["ericshen118@gmail.com"] = "e",
    ["erics118.github"] = "g",
    ["cornellev.org.github"] = "c",
}

-- header text for each BackendState, where the tunnel being down counts as Stopped
local state_names = {
    Running = "Connected",
    Stopped = "Disconnected",
    Starting = "Connecting",
    NoState = "Connecting",
    NeedsLogin = "Needs login",
    NeedsMachineAuth = "Needs approval",
}

local tailscale = sbar.add_symbol_item("tailscale", {
    position = "right",
    padding_left = 2,
    padding_right = 1,
    icon = { width = 34 },
    label = { drawing = false },
    update_freq = 60,
    popup = { align = "left", height = 24 },
})

local dim = colors.with_alpha(colors.text, 0.6)

local state = nil
local profiles = {}
local switching = nil

local update_popup, update_status

local header = sbar.add_popup_row(tailscale, "tailscale_header", "Tailscale", dim)

local symbol_rows = sbar.symbol_rows(tailscale)
local rows = {}
for i = 1, 6 do
    ---@type { item: table, profile: { id: string, tailnet: string, selected: boolean }? }
    local row = { profile = nil }
    row.item = symbol_rows.add("tailscale_tailnet." .. i)
    row.item:subscribe("mouse.clicked", function()
        local profile = row.profile
        if not profile or switching or (profile.selected and state == "Running") then
            return
        end
        switching = profile.id
        update_popup()
        -- each tailnet saves its own on/off setting, so a switch alone can leave it off
        -- up would wait forever on a tailnet that needs a login or approval
        local connect = '%s switch %s; %s | grep -q \'"BackendState": "Needs\' || %s up'
        sbar.exec(connect:format(cli, profile.id, status_command, cli), function()
            switching = nil
            update_status()
        end)
    end)
    rows[i] = row
end

local toggle_row = sbar.add_popup_row(tailscale, "tailscale_toggle", "Connect")

function update_popup()
    header:set({ label = "Tailscale - " .. (state_names[state] or "Unknown") })
    for i, row in ipairs(rows) do
        local profile = profiles[i]
        row.profile = profile
        if not profile then
            row.item:set({ drawing = false })
        else
            local spinning = profile.id == switching
            symbol_rows.show(row.item, {
                symbol = spinning and "progress.indicator" or "tailscale",
                color = profile.selected and colors.blue or colors.text,
                size = spinning and 15 or logo_size,
            }, profile.tailnet)
        end
    end
    toggle_row:set({ label = state == "Running" and "Disconnect" or "Connect" })
end

local function update_bar()
    local running = state == "Running"
    local tailnet = nil
    for _, profile in ipairs(profiles) do
        if profile.selected then
            tailnet = profile.tailnet
        end
    end

    sbar.set_symbol(tailscale, {
        symbol = running and "tailscale" or "tailscale.off",
        color = colors.text,
        size = logo_size,
        labeled = tailnet ~= nil,
    }, {
        label = {
            drawing = tailnet ~= nil,
            string = short_names[tailnet] or tailnet,
            color = running and colors.text or dim,
        },
    })
end

function update_status()
    local status = 'if %s; then %s; else echo \'{"BackendState": "Stopped"}\'; fi'
    sbar.exec(status:format(tunnel_up, status_command), function(result)
        state = type(result) == "table" and result.BackendState or nil

        -- with the tunnel down this prints nothing, and the last list stays
        sbar.exec(tunnel_up .. " && " .. cli .. " switch --list --json", function(list)
            if type(list) == "table" then
                profiles = list
            end
            update_bar()
            update_popup()
        end)
    end)
end

tailscale:subscribe({ "routine", "forced", "system_woke" }, update_status)

local function toggle()
    sbar.exec(cli .. (state == "Running" and " down" or " up"), update_status)
end

tailscale:subscribe("mouse.clicked", function(env)
    if env.BUTTON == "right" then
        toggle()
        return
    end
    local drawing = tailscale:query().popup.drawing
    sbar.toggle_popup(tailscale.name)
    if drawing == "off" then
        update_status()
    end
end)

toggle_row:subscribe("mouse.clicked", toggle)
