-- just-os: Hyprland 0.57 reports a Lua bind only as HL.Dispatcher(...) plus a
-- number, so `hyprctl binds` cannot say what a key runs. This file records each
-- dispatcher's call and sets it as the bind's description: the shell command for
-- exec_cmd, "dsp:<name> <args>" for the others. jos-launch and jos-keybindings
-- read it back from `hyprctl binds -j`. Load it before the first hl.bind.
local recorded = setmetatable({}, { __mode = "k" })

local function ser(v)
  if type(v) ~= "table" then return tostring(v) end
  local keys = {}
  for k in pairs(v) do keys[#keys + 1] = tostring(k) end
  table.sort(keys)
  local parts = {}
  for _, k in ipairs(keys) do parts[#parts + 1] = k .. "=" .. tostring(v[k]) end
  return table.concat(parts, " ")
end

local function wrap(tbl, path)
  for name, fn in pairs(tbl) do
    if type(fn) == "function" then
      local full = path .. name
      tbl[name] = function(...)
        local d = fn(...)
        if type(d) == "userdata" then
          if full == "exec_cmd" then
            recorded[d] = tostring((...))
          else
            local args = {}
            for i = 1, select("#", ...) do args[#args + 1] = ser((select(i, ...))) end
            recorded[d] = ("dsp:" .. full .. " " .. table.concat(args, " ")):gsub("%s+$", "")
          end
        end
        return d
      end
    elseif type(fn) == "table" then
      wrap(fn, path .. name .. ".")
    end
  end
end
wrap(hl.dsp, "")

local bind = hl.bind
hl.bind = function(keys, dispatcher, opts)
  opts = opts or {}
  if opts.description == nil and recorded[dispatcher] then opts.description = recorded[dispatcher] end
  return bind(keys, dispatcher, opts)
end
