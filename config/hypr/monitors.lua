-- Monitor rules (just-os default). jos display (Super+Ctrl+D) writes the two
-- files read below into ~/.config/hypr (your state, never replaced by updates).
--
-- monitor-layout.lua keeps one layout per set of connected monitors ("desk").
-- The set whose monitors are exactly the ones connected now is applied; with
-- no such set, each known monitor keeps its mode, scale and rotation from the
-- most recent set it is in and is placed automatically. The older hyprlayout
-- file (one table keyed by description, no sets) counts as one set.
local ok, layout = pcall(dofile, os.getenv("HOME") .. "/.config/hypr/monitor-layout.lua")
if ok and type(layout) == "table" then
  local sets = layout.sets
  if type(sets) ~= "table" then sets = { layout } end

  local function key(descs)
    table.sort(descs)
    return table.concat(descs, "\n")
  end
  -- Every connected monitor, on, off or mirroring.
  local function connected()
    local descs = {}
    for _, m in ipairs(hl.get_monitors({ all = true })) do table.insert(descs, m.description) end
    return key(descs)
  end
  local function setKey(set)
    local descs = {}
    for desc in pairs(set) do table.insert(descs, desc) end
    return key(descs)
  end

  local now = connected()
  local match
  for _, set in ipairs(sets) do
    if type(set) == "table" and setKey(set) == now then match = set; break end
  end

  if match then
    for desc, p in pairs(match) do
      if p.disabled then
        hl.monitor({ output = "desc:" .. desc, disabled = true })
      else
        hl.monitor({
          output = "desc:" .. desc,
          mode = p.mode or "preferred",
          position = p.x .. "x" .. p.y,
          scale = p.scale,
          transform = p.transform or 0,
          mirror = p.mirror and ("desc:" .. p.mirror) or "",
        })
      end
    end
  else
    local done = {}
    for _, set in ipairs(sets) do
      for desc, p in pairs(set) do
        if not done[desc] and not p.disabled and not p.mirror then
          done[desc] = true
          hl.monitor({ output = "desc:" .. desc, mode = p.mode or "preferred", position = "auto",
            scale = p.scale, transform = p.transform or 0 })
        end
      end
    end
  end

  -- Hotplug doesn't re-run this file. Once a new set has settled, reload the
  -- config so the block above runs for it. A time stamp stops reload loops;
  -- if a reload was under 3 s ago, check again once the 3 s are over.
  local stamp = (os.getenv("XDG_RUNTIME_DIR") or "/tmp") .. "/jos-monitors-reload"
  local function check()
    if connected() == now then return end
    local f = io.open(stamp)
    local last = f and f:read("*n") or 0
    if f then f:close() end
    local wait = 3 - (os.time() - last)
    if wait > 0 then hl.timer(check, { timeout = wait * 1000 + 200, type = "oneshot" }); return end
    f = io.open(stamp, "w")
    if f then f:write(tostring(os.time())); f:close() end
    hl.dispatch(hl.dsp.reload_config())
  end
  -- After the workspace moves below (500 ms), so they aren't cut short.
  local function later() hl.timer(check, { timeout = 1000, type = "oneshot" }) end
  hl.on("monitor.added", later)
  hl.on("monitor.removed", later)
  later() -- at start, monitors may show up after this file ran
end

-- Lid closed while another monitor is connected: the laptop screen is off, and
-- its windows move to the other screens. Runs at every (re)load; the lid
-- switch reloads the config (hyprland.lua), so opening the lid brings it back.
local function lid_closed()
  for _, dir in ipairs({ "LID", "LID0", "LID1" }) do
    local f = io.open("/proc/acpi/button/lid/" .. dir .. "/state")
    if f then
      local s = f:read("*a") or ""
      f:close()
      return s:find("closed") ~= nil
    end
  end
  return false
end
if lid_closed() then
  local internal, others = nil, 0
  for _, m in ipairs(hl.get_monitors({ all = true })) do
    if m.name:match("^eDP") or m.name:match("^LVDS") or m.name:match("^DSI") then
      internal = internal or m.name
    else
      others = others + 1
    end
  end
  if internal and others > 0 then hl.monitor({ output = internal, disabled = true }) end
end

-- Default workspaces per monitor set, saved by jos display (a, Workspace) to
-- monitor-workspaces.lua. Without that file nothing happens. A pin applies only
-- while exactly that set of monitors is connected; any other set starts as usual.
local ok, sets = pcall(dofile, os.getenv("HOME") .. "/.config/hypr/monitor-workspaces.lua")
if ok and type(sets) == "table" then
  -- One disabled rule per pin; sync() enables only the set that matches exactly
  -- the monitors connected now.
  local groups = {}
  for _, pins in ipairs(sets) do
    local g = { pins = pins, rules = {} }
    for desc, ws in pairs(pins) do
      if ws > 0 then
        table.insert(g.rules, { ws = ws, desc = desc, rule = hl.workspace_rule({
          workspace = tostring(ws), monitor = "desc:" .. desc, default = true, enabled = false,
        }) })
      end
    end
    table.insert(groups, g)
  end

  -- While jos-mirror runs (its state file exists) the pins stay off, so the
  -- workspaces it moved are not pulled back and none is created on a mirror.
  local mirror_state = (os.getenv("XDG_RUNTIME_DIR") or "/tmp") .. "/jos-mirror"
  local function sync(move)
    local mf = io.open(mirror_state)
    if mf then mf:close() end
    local connected, count = {}, 0
    for _, m in ipairs(hl.get_monitors()) do
      connected[m.description] = true
      count = count + 1
    end
    for _, g in ipairs(groups) do
      local n, match = 0, true
      for desc in pairs(g.pins) do
        n = n + 1
        match = match and connected[desc] == true
      end
      match = match and n == count and not mf
      for _, r in ipairs(g.rules) do
        r.rule:set_enabled(match)
        if match and move then
          hl.dispatch(hl.dsp.workspace.move({ workspace = tostring(r.ws), monitor = "desc:" .. r.desc }))
        end
      end
    end
  end

  sync(false)
  jos_sync_pins = sync -- jos-mirror calls it on mirror off to turn the pins on again
  -- A fresh Hyprland start (not a reload) forgets a mirror left over from a
  -- crash: the state file survives in XDG_RUNTIME_DIR but wl-mirror is gone.
  hl.on("hyprland.start", function() os.remove(mirror_state); sync(false) end)
  -- Hotplug doesn't re-run this file; re-check once the new set has settled.
  local function later() hl.timer(function() sync(true) end, { timeout = 500, type = "oneshot" }) end
  hl.on("monitor.added", later)
  hl.on("monitor.removed", later)
end
