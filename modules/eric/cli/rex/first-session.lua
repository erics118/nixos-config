-- a session opened while no others exist becomes nixos-config, in ~/nixos-config.
-- it must have a name rex chose and start in the home folder, so one opened for a project keeps its own
local terminal = "com.superlogical.terminal"
local home = os.getenv("HOME")

-- seconds since the session was made, from the millisecond timestamp its uuidv7 id starts with
local function age(session_id)
    local high, low = session_id:match("^session:(%x+)%-(%x+)")
    return os.time() - tonumber(high .. low, 16) / 1000
end

-- the session's first pane and its folder.
-- it retries, since the pane can come after the session, and login reports no folder until the shell starts
local function first_pane(session_id)
    for _ = 1, 30 do
        local list = rex.call("session.list_blocks", { session_id = session_id })
        local block = list and list.blocks and list.blocks[1]
        if block then
            local pane = { session_id = session_id, block_id = block.block_id }
            local process = rex.block.call(terminal, "process", pane) or {}
            local cwd = (process.foreground or {}).cwd or (process.child or {}).cwd
            if cwd then
                return pane, cwd
            end
        end
        rex.sleep(0.1)
    end
end

local function name_first_session()
    local sessions = rex.call("session.list", {}).sessions or {}
    local session = sessions[1]
    -- rex chooses names like quiet-meadow
    if #sessions ~= 1 or not session.label:match("^%l+%-%l+$") or age(session.session_id) > 5 then
        return
    end
    local pane, cwd = first_pane(session.session_id)
    if cwd ~= home then
        return
    end
    pane.data = " cd ~/nixos-config && clear\r"
    rex.block.call(terminal, "write", pane)
    rex.call("session.set_label", { session_id = session.session_id, label = "nixos-config" })
end

rex.on("session_created", name_first_session)

-- a session made as the server started came before this script could hear of it.
-- session calls fail until the script listens, which is after this file has run
rex.after(0, name_first_session)
