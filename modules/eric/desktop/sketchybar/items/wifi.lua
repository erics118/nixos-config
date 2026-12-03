-- the signed copy that holds the location grant, installed by sketchybar.nix
local status_command = "/Applications/SketchybarWifi.app/Contents/MacOS/sketchybar-wifi"

local wifi = sbar.add_symbol_item("wifi", {
    position = "right",
    padding_left = 2,
    padding_right = 1,
    icon = { width = 34 },
    label = { drawing = false },
    update_freq = 60,
})

local function update_status()
    sbar.exec(status_command, function(status)
        if type(status) ~= "table" then
            return
        end

        local connected = status.name ~= ""
        sbar.set_symbol(wifi, {
            symbol = status.power and "wifi" or "wifi.slash",
            color = colors.text,
            size = 15,
            value = status.power and status.strength or nil,
            labeled = connected,
        }, { label = { drawing = connected, string = status.name } })
    end)
end

-- wifi_change fires on any primary ipv4 change, so switching networks anywhere refreshes the name
wifi:subscribe({ "routine", "forced", "wifi_change", "system_woke" }, update_status)
