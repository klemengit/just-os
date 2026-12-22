
-- -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- --
-- just-os DEFAULT HYPRLAND CONFIG (replaced by updates).  --
-- Do not edit: put your own lines in ~/.config/hypr/user.lua --
-- -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- --


-- This is an example Hyprland Lua config file.
-- Refer to the wiki for more information.
-- https://wiki.hypr.land/configuring/

-- Please note not all available settings / options are set here.
-- For a full list, see the wiki

-- You can (and should!!) split this configuration into multiple files
-- Create your files separately and then require them like this:
-- require("myColors")


------------------
---- MONITORS ----
------------------

-- See https://wiki.hypr.land/configuring/core/monitors/
hl.monitor({
    output   = "",
    mode     = "preferred",
    position = "auto",
    scale    = "auto",
})


---------------------
---- MY PROGRAMS ----
---------------------

-- Set programs that you use
local terminal = "foot"
local menu     = "jos-launch"


-------------------
---- AUTOSTART ----
-------------------

-- See https://wiki.hypr.land/configuring/core/autostart/

-- Autostart necessary processes (like notifications daemons, status bars, etc.)
-- Or execute your favorite apps at launch like this:
--
hl.on("hyprland.start", function ()
    -- jos-theme init makes sure the theme link exists: foot, fuzzel, hyprlock and mako
    -- include files from it (mako at its start, so one after the other)
    hl.exec_cmd("jos-theme init; exec mako")
    hl.exec_cmd("hypridle")
    -- The bar (waybar), as a service that starts it again if it stops
    -- (stop first: one left from a crashed session has the wrong environment)
    hl.exec_cmd("systemctl --user stop jos-bar; jos-bar")
    -- jos-bg keeps the choice as a symlink; fall back to the default picture
    local bg = os.getenv("HOME") .. "/.local/state/just-os/background"
    local f = io.open(bg, "r")
    if f then f:close() else bg = "/usr/share/just-os/backgrounds/milky-way-ridge.webp" end
    hl.exec_cmd("swaybg -m fill -i " .. bg)
    -- Password window when an app needs admin rights (polkit)
    hl.exec_cmd("/usr/lib/hyprpolkitagent/hyprpolkitagent")
    -- USB drives: mount when plugged in, with a notification
    hl.exec_cmd("udiskie --automount --notify --no-tray")
    -- Clipboard history for jos-clipboard (text and images, last 200); starts empty
    -- at each login, so a copied password does not stay on the disk for weeks
    hl.exec_cmd('rm -f "${XDG_CACHE_HOME:-$HOME/.cache}/cliphist/db"; exec wl-paste --watch cliphist -max-items 200 store')
    -- Once after install: offers the GitHub login when the installer could not get the private repos
    hl.exec_cmd("jos-github-login --first")
    -- Low battery warnings (20 % and 10 %); exits by itself on a machine without battery
    hl.exec_cmd("jos-battery")
    -- Warn before memory runs out; a click on the warning lists what can be closed
    hl.exec_cmd("jos-memory")
end)


-------------------------------
---- ENVIRONMENT VARIABLES ----
-------------------------------

-- See https://wiki.hypr.land/configuring/core/environment-variables/

hl.env("XCURSOR_SIZE", "24")
hl.env("HYPRCURSOR_SIZE", "24")
hl.env("LANG", "en_US.UTF-8")
-- Qt apps draw natively on Wayland (through XWayland they are blurred on a
-- scaled screen); X is the fallback for a Qt without the Wayland plugin.
hl.env("QT_QPA_PLATFORM", "wayland;xcb")


-----------------------
----- PERMISSIONS -----
-----------------------

-- See https://wiki.hypr.land/configuring/core/advanced-configuration/permissions/
-- Please note permission changes here require a Hyprland restart and are not applied on-the-fly
-- for security reasons

-- hl.config({
--   ecosystem = {
--     enforce_permissions = true,
--   },
-- })

-- hl.permission("/usr/(bin|local/bin)/grim", "screencopy", "allow")
-- hl.permission("/usr/(lib|libexec|lib64)/xdg-desktop-portal-hyprland", "screencopy", "allow")
-- hl.permission("/usr/(bin|local/bin)/hyprpm", "plugin", "allow")


-----------------------
---- LOOK AND FEEL ----
-----------------------

-- Refer to https://wiki.hypr.land/configuring/core/config-options/
hl.config({
    general = {
        gaps_in  = 2,
        gaps_out = 4,

        border_size = 2,

        col = {
            active_border   = { colors = {"rgba(33ccffee)", "rgba(00ff99ee)"}, angle = 45 },
            inactive_border = "rgba(595959aa)",
        },

        -- Set to true to enable resizing windows by clicking and dragging on borders and gaps
        resize_on_border = false,

        -- Please see https://wiki.hypr.land/configuring/extra/tearing/ before you turn this on
        allow_tearing = false,

        layout = "dwindle",
    },

    decoration = {
        rounding       = 4,
        rounding_power = 2,

        -- Change transparency of focused and unfocused windows
        active_opacity   = 1.0,
        inactive_opacity = 1.0,

        shadow = {
            enabled      = false,
            range        = 4,
            render_power = 3,
            color        = 0xee1a1a1a,
        },

        blur = {
            enabled   = false,
            size      = 3,
            passes    = 1,
            vibrancy  = 0.1696,
        },
    },

    animations = {
        enabled = true,
    },
})

-- Border colours of the chosen theme (jos-theme); without a choice the ones above stay.
pcall(dofile, os.getenv("HOME") .. "/.local/state/just-os/theme/hypr.lua")

-- Default curves and animations, see https://wiki.hypr.land/configuring/core/animations/
hl.curve("easeOutQuint",   { type = "bezier", points = { {0.23, 1},    {0.32, 1}    } })
hl.curve("easeInOutCubic", { type = "bezier", points = { {0.65, 0.05}, {0.36, 1}    } })
hl.curve("linear",         { type = "bezier", points = { {0, 0},       {1, 1}       } })
hl.curve("almostLinear",   { type = "bezier", points = { {0.5, 0.5},   {0.75, 1}    } })
hl.curve("quick",          { type = "bezier", points = { {0.15, 0},    {0.1, 1}     } })

-- Default springs
hl.curve("easy",           { type = "spring", mass = 1, stiffness = 238.1191, damping = 24.21279333 })

hl.animation({ leaf = "global",        enabled = true,  speed = 10,   bezier = "default" })
hl.animation({ leaf = "border",        enabled = true,  speed = 5.39, bezier = "easeOutQuint" })
hl.animation({ leaf = "windows",       enabled = true,  speed = 4.79, spring = "easy" })
hl.animation({ leaf = "windowsIn",     enabled = true,  speed = 4.1,  spring = "easy",         style = "popin 87%" })
hl.animation({ leaf = "windowsOut",    enabled = true,  speed = 1.49, bezier = "linear",       style = "popin 87%" })
hl.animation({ leaf = "fadeIn",        enabled = true,  speed = 1.73, bezier = "almostLinear" })
hl.animation({ leaf = "fadeOut",       enabled = true,  speed = 1.46, bezier = "almostLinear" })
hl.animation({ leaf = "fade",          enabled = true,  speed = 3.03, bezier = "quick" })
hl.animation({ leaf = "layers",        enabled = true,  speed = 3.81, bezier = "easeOutQuint" })
hl.animation({ leaf = "layersIn",      enabled = true,  speed = 4,    bezier = "easeOutQuint", style = "fade" })
hl.animation({ leaf = "layersOut",     enabled = true,  speed = 1.5,  bezier = "linear",       style = "fade" })
hl.animation({ leaf = "fadeLayersIn",  enabled = true,  speed = 1.79, bezier = "almostLinear" })
hl.animation({ leaf = "fadeLayersOut", enabled = true,  speed = 1.39, bezier = "almostLinear" })
hl.animation({ leaf = "workspaces",    enabled = true,  speed = 1.94, bezier = "almostLinear", style = "fade" })
hl.animation({ leaf = "workspacesIn",  enabled = true,  speed = 1.21, bezier = "almostLinear", style = "fade" })
hl.animation({ leaf = "workspacesOut", enabled = true,  speed = 1.94, bezier = "almostLinear", style = "fade" })
hl.animation({ leaf = "zoomFactor",    enabled = true,  speed = 7,    bezier = "quick" })

-- Ref https://wiki.hypr.land/configuring/core/rules/workspace-rules/
-- "Smart gaps" / "No gaps when only"
-- uncomment all if you wish to use that.
-- hl.workspace_rule({ workspace = "w[tv1]", gaps_out = 0, gaps_in = 0 })
-- hl.workspace_rule({ workspace = "f[1]",   gaps_out = 0, gaps_in = 0 })
-- hl.window_rule({
--     name  = "no-gaps-wtv1",
--     match = { float = false, workspace = "w[tv1]" },
--     border_size = 0,
--     rounding    = 0,
-- })
-- hl.window_rule({
--     name  = "no-gaps-f1",
--     match = { float = false, workspace = "f[1]" },
--     border_size = 0,
--     rounding    = 0,
-- })

-- See https://wiki.hypr.land/configuring/layouts/dwindle-layout/ for more
hl.config({
    dwindle = {
        preserve_split = true, -- You probably want this
    },
})

-- See https://wiki.hypr.land/configuring/layouts/master-layout/ for more
hl.config({
    master = {
        new_status = "master",
    },
})

-- See https://wiki.hypr.land/configuring/layouts/scrolling-layout/ for more
hl.config({
    scrolling = {
        fullscreen_on_one_column = true,
    },
})

----------------
----  MISC  ----
----------------

-- X11 apps are not stretched on scaled monitors; they scale themselves (see jos-x11-scale).
hl.config({
    xwayland = {
        force_zero_scaling = true,
    },
})

-- Do not switch a monitor to HDR for a full-screen window: the screen goes
-- black for a moment and normal pages get wrong colours.
hl.config({
    render = {
        cm_auto_hdr = 0,
    },
})

hl.config({
    misc = {
        force_default_wallpaper = -1,    -- Set to 0 or 1 to disable the anime mascot wallpapers
        disable_hyprland_logo   = false, -- If true disables the random hyprland logo / anime girl background. :(
    },
})


----------------
---- LAYERS ----
----------------

hl.config({
    layers = {
        allow_new_top_layers_over_existing_fullscreen = true, -- Set to false to make newly mapped top layers render below existing covering fullscreen window
    },
})


---------------
---- INPUT ----
---------------

-- Keyboard layout of the system (set by the installer, changed with
-- localectl set-x11-keymap): XKB* lines of /etc/vconsole.conf. user.lua can override it.
local xkb = { XKBLAYOUT = "us", XKBVARIANT = "", XKBOPTIONS = "" }
do
    local f = io.open("/etc/vconsole.conf")
    if f then
        for line in f:lines() do
            local k, v = line:match("^%s*(XKB%u+)%s*=%s*\"?([^\"]*)\"?%s*$")
            if k and xkb[k] ~= nil then xkb[k] = v end
        end
        f:close()
    end
end

hl.config({
    input = {
        kb_layout  = xkb.XKBLAYOUT,
        kb_variant = xkb.XKBVARIANT,
        kb_model   = "",
        kb_options = xkb.XKBOPTIONS,
        kb_rules   = "",

        follow_mouse = 2, -- focus changes on click only; hovering does not steal keyboard focus
        float_switch_override_focus = 0, -- nor when the pointer crosses between a floating window and a tiled one

        repeat_delay = 200, -- ms a key is held before it repeats (Hyprland: 600)
        repeat_rate = 40, -- then repeats per second (Hyprland: 25)

        sensitivity = 0, -- -1.0 - 1.0, 0 means no modification.

        touchpad = {
            natural_scroll = true, -- content follows the fingers
        },
    },
})

hl.gesture({
    fingers = 3,
    direction = "horizontal",
    action = "workspace"
})


---------------------
---- KEYBINDINGS ----
---------------------

local mainMod = "SUPER"

-- Record what each bind runs as its description (read by jos-launch, jos-keybindings)
dofile("/usr/share/just-os/hypr/jos-binds.lua")

-- Core window-manager keys (same as Omarchy)
hl.bind(mainMod .. " + RETURN", hl.dsp.exec_cmd("launch-or-focus '^foot$' " .. terminal))  -- focus an open terminal, else open one
hl.bind(mainMod .. " + SPACE",  hl.dsp.exec_cmd(menu))
hl.bind(mainMod .. " + W",      hl.dsp.window.close())
hl.bind(mainMod .. " + Q",      hl.dsp.window.close())
hl.bind(mainMod .. " + T",      hl.dsp.window.float({ action = "toggle" }))
hl.bind(mainMod .. " + F",      hl.dsp.window.fullscreen({ mode = "fullscreen" }))
hl.bind(mainMod .. " + ALT + F", hl.dsp.window.fullscreen({ mode = "maximized" }))
hl.bind(mainMod .. " + ALT + J", hl.dsp.layout("togglesplit"))    -- dwindle only (Super+J moves windows, as on the main laptop)
hl.bind(mainMod .. " + CTRL + L", hl.dsp.exec_cmd("loginctl lock-session"))  -- lock, as Omarchy
hl.bind(mainMod .. " + SHIFT + M", hl.dsp.exec_cmd("hyprctl dispatch 'hl.dsp.exit()'"))

-- Move focus with mainMod + arrow keys
hl.bind(mainMod .. " + left",  hl.dsp.focus({ direction = "left" }))
hl.bind(mainMod .. " + right", hl.dsp.focus({ direction = "right" }))
hl.bind(mainMod .. " + up",    hl.dsp.focus({ direction = "up" }))
hl.bind(mainMod .. " + down",  hl.dsp.focus({ direction = "down" }))

-- Workspaces are global, like Omarchy's global mode: Super+N opens workspace N
-- on the focused monitor (or focuses the monitor that already shows it).
-- Super+1..9, Super+0 = workspace 1..10; Super+Shift+N moves the active window.
for n = 1, 10 do
  local key = tostring(n % 10)
  hl.bind(mainMod .. " + " .. key, hl.dsp.focus({ workspace = tostring(n) }),
    { description = "dsp:focus workspace=" .. n })
  hl.bind(mainMod .. " + SHIFT + " .. key, hl.dsp.window.move({ workspace = tostring(n) }),
    { description = "dsp:window.move workspace=" .. n })
end
hl.bind(mainMod .. " + TAB",         hl.dsp.focus({ workspace = "m+1" }))
hl.bind(mainMod .. " + SHIFT + TAB", hl.dsp.focus({ workspace = "m-1" }))

-- Alt+Tab / Alt+Shift+Tab: next / previous window on this workspace, as Omarchy.
-- The window also comes to the front, so floating ones are not left behind others.
for keys, forward in pairs({ ["ALT + TAB"] = true, ["ALT + SHIFT + TAB"] = false }) do
  hl.bind(keys, function()
    hl.dispatch(hl.dsp.window.cycle_next({ next = forward }))
    hl.dispatch(hl.dsp.window.bring_to_top())
  end, { description = "dsp:window.cycle_next next=" .. tostring(forward) })
end

-- Between monitors, as on the main laptop: Super+H/J/K/L moves the active
-- window to the monitor in that direction, Super+Shift+H/J/K/L the whole workspace.
-- With no monitor there nothing happens (the dispatcher alone shows an error).
for key, dir in pairs({ H = "l", J = "d", K = "u", L = "r" }) do
  local function to_monitor(move)
    return function()
      if hl.get_monitor(dir) then hl.dispatch(move) end
    end
  end
  hl.bind(mainMod .. " + " .. key, to_monitor(hl.dsp.window.move({ monitor = dir })),
    { description = "dsp:window.move monitor=" .. dir })
  hl.bind(mainMod .. " + SHIFT + " .. key, to_monitor(hl.dsp.workspace.move({ monitor = dir })),
    { description = "dsp:workspace.move monitor=" .. dir })
end

-- Scratchpad (special workspace)
hl.bind(mainMod .. " + S",         hl.dsp.workspace.toggle_special("scratchpad"))
hl.bind(mainMod .. " + ALT + S",   hl.dsp.window.move({ workspace = "special:scratchpad", follow = false }))

-- Move/resize windows with mainMod + LMB/RMB and dragging
hl.bind(mainMod .. " + mouse:272", hl.dsp.window.drag(),   { mouse = true })
hl.bind(mainMod .. " + mouse:273", hl.dsp.window.resize(), { mouse = true })

-- App slots: one line per binding.
-- focus_or_launch: focus the first window whose class matches, else start it
-- (/usr/local/bin/launch-or-focus).
local function focus_or_launch(key, class_regex, cmd)
    hl.bind(key, hl.dsp.exec_cmd("launch-or-focus '" .. class_regex .. "' " .. cmd))
end

-- scratchpad_app: the window lives in special:<name>; the key toggles it and
-- starts the app first if no window matches.
local function scratchpad_app(key, name, class_regex, cmd)
    hl.window_rule({ name = "scratchpad-" .. name, match = { class = class_regex }, workspace = "special:" .. name })
    hl.bind(key, hl.dsp.exec_cmd(
        "hyprctl dispatch 'hl.dsp.workspace.toggle_special(\"" .. name .. "\")'; "
        .. "hyprctl clients -j | jq -e '[.[] | select(.class | test(\"" .. class_regex .. "\"))] | length == 0' >/dev/null "
        .. "&& setsid " .. cmd .. " >/dev/null 2>&1 &"))
end

focus_or_launch(mainMod .. " + B", "^brave-origin", "brave-origin")
scratchpad_app(mainMod .. " + SHIFT + T", "activity", "^jos-top$", "foot --app-id=jos-top -e jos top")

-- Laptop multimedia keys for volume and LCD brightness (jos-osd changes the value, then shows a bar)
-- Lid: with another monitor connected the laptop screen goes off while the lid is
-- closed (monitors.lua, read again by the reload). With sleep disabled
-- (jos-nosleep) lock and switch the screen off; else logind suspends.
hl.bind("switch:on:Lid Switch",  hl.dsp.exec_cmd("hyprctl reload; jos-nosleep --lid closed"), { locked = true })
hl.bind("switch:off:Lid Switch", hl.dsp.exec_cmd("hyprctl reload; jos-nosleep --lid open"),   { locked = true })
hl.bind("XF86PowerOff",         hl.dsp.exec_cmd("jos-menu System")) -- short press; hold = power off (logind)
hl.bind("XF86AudioRaiseVolume",  hl.dsp.exec_cmd("jos-osd volume up"), { locked = true, repeating = true })
hl.bind("XF86AudioLowerVolume",  hl.dsp.exec_cmd("jos-osd volume down"), { locked = true, repeating = true })
hl.bind("XF86AudioMute",        hl.dsp.exec_cmd("jos-osd volume mute"), { locked = true, repeating = true })
hl.bind("XF86AudioMicMute",     hl.dsp.exec_cmd("jos-osd mic mute"), { locked = true, repeating = true })
hl.bind("XF86MonBrightnessUp",  hl.dsp.exec_cmd("jos-osd brightness up"), { locked = true, repeating = true })
hl.bind("XF86MonBrightnessDown",hl.dsp.exec_cmd("jos-osd brightness down"), { locked = true, repeating = true })

-- Requires playerctl
hl.bind("XF86AudioNext",  hl.dsp.exec_cmd("playerctl next"),       { locked = true })
hl.bind("XF86AudioPause", hl.dsp.exec_cmd("playerctl play-pause"), { locked = true })
hl.bind("XF86AudioPlay",  hl.dsp.exec_cmd("playerctl play-pause"), { locked = true })
hl.bind("XF86AudioPrev",  hl.dsp.exec_cmd("playerctl previous"),   { locked = true })


--------------------------------
---- WINDOWS AND WORKSPACES ----
--------------------------------

-- See https://wiki.hypr.land/configuring/core/rules/

-- Example window rules that are useful

local suppressMaximizeRule = hl.window_rule({
    -- Ignore maximize requests from all apps. You'll probably like this.
    name  = "suppress-maximize-events",
    match = { class = ".*" },

    suppress_event = "maximize",
})
-- suppressMaximizeRule:set_enabled(false)

hl.window_rule({
    -- Fix some dragging issues with XWayland
    name  = "fix-xwayland-drags",
    match = {
        class      = "^$",
        title      = "^$",
        xwayland   = true,
        float      = true,
        fullscreen = false,
        pin        = false,
    },

    no_focus = true,
})

-- Layer rules also return a handle.
-- local overlayLayerRule = hl.layer_rule({
--     name  = "no-anim-overlay",
--     match = { namespace = "^my-overlay$" },
--     no_anim = true,
-- })
-- overlayLayerRule:set_enabled(false)

-- Hyprland-run windowrule
hl.window_rule({
    name  = "move-hyprland-run",
    match = { class = "hyprland-run" },

    move  = "20 monitor_h-120",
    float = true,
})

-- just-os popups: TUIs opened from the bar float, centred, fixed size
hl.window_rule({ name = "jos-popup", match = { class = "^jos-popup$" }, float = true, center = true, size = "760 480" })

-- VPN sign-in (gpconnect): in front of the VPN popup that opened it, not in the grid behind it
hl.window_rule({ name = "vpn-login", match = { initial_title = "^GlobalProtect login$" }, float = true, center = true, size = "620 780" })

-- Bitwarden's own window (passkey and unlock prompts): floating, at the size its page is made for.
-- 380 x 630 is what Bitwarden asks for; the class holds the extension's ID.
hl.window_rule({ name = "bitwarden-popout", match = { class = "^[a-z]+-nngceckbapebfimnlniiiahkandclblb-.*$" }, float = true, center = true, size = { 380, 630 } })

-- Webcam overlay of jos-record: floats on top of every workspace, never takes focus
hl.window_rule({ name = "jos-webcam", match = { class = "^jos-webcam$" }, float = true, pin = true, no_initial_focus = true, no_dim = true })

-- Popups, same keys as Omarchy's panels
local function popup(cmd) return hl.dsp.exec_cmd("jos-popup " .. cmd) end
hl.bind(mainMod .. " + CTRL + N", popup("jos wifi"))
hl.bind(mainMod .. " + CTRL + B", popup("bluetui"))
hl.bind(mainMod .. " + CTRL + A", popup("jos audio"))
hl.bind(mainMod .. " + CTRL + D", popup("jos display"))
hl.bind(mainMod .. " + CTRL + P", popup("jos power"))
hl.bind(mainMod .. " + CTRL + X", popup("jos agents"))
hl.bind(mainMod .. " + CTRL + U", popup("jos drives"))

-- Extras (optional parts switched on by jos sync): their keys only when on
local function extra_enabled(name)
    local f = io.open(os.getenv("HOME") .. "/.local/state/just-os/extras", "r")
    if not f then return false end
    local txt = f:read("a")
    f:close()
    for n in txt:gmatch("%S+") do
        if n == name then return true end
    end
    return false
end
if extra_enabled("vpn") or extra_enabled("tailscale") then
    hl.bind(mainMod .. " + CTRL + V", popup("jos vpn"))
end

-- Clipboard history (Super+Ctrl+V is the VPN here)
hl.bind(mainMod .. " + ALT + V", hl.dsp.exec_cmd("jos-clipboard"))

-- Notifications: dismiss the newest, or all ("Last notification" in the launcher brings one back)
hl.bind(mainMod .. " + comma",         hl.dsp.exec_cmd("makoctl dismiss"), { description = "Dismiss notification" })
hl.bind(mainMod .. " + SHIFT + comma", hl.dsp.exec_cmd("makoctl dismiss --all"), { description = "Dismiss all notifications" })

-- Monitor layout saved by jos display
dofile("/usr/share/just-os/hypr/monitors.lua")

-- Nightlight toggle (also a click on the moon in the bar)
hl.bind(mainMod .. " + CTRL + SHIFT + N", hl.dsp.exec_cmd("jos-nightlight"))

-- Light/dark theme toggle (also "Light/dark theme" in the launcher)
hl.bind(mainMod .. " + CTRL + T", hl.dsp.exec_cmd("jos-theme"))

-- Keybindings list (read-only, searchable; Super+K moves windows, as on the main laptop)
hl.bind(mainMod .. " + ALT + K", hl.dsp.exec_cmd("jos-keybindings"))

-- just-os system menu (Omarchy-style, drawn with fuzzel)
hl.bind(mainMod .. " + ALT + SPACE", hl.dsp.exec_cmd("jos-menu"))

-- Screenshot and recording
hl.bind(mainMod .. " + SHIFT + S", hl.dsp.exec_cmd("omasnap --capture-region"))  -- region: copy + save + preview
hl.bind("ALT + Print", hl.dsp.exec_cmd("jos-record"))                    -- stop, or open the recording options (area or full screen, sound, webcam)
hl.layer_rule({ match = { namespace = "^omasnap$" }, no_anim = true })


---------------------
---- USER CONFIG ----
---------------------

-- Loaded last, so it wins. An error in it is reported; everything above stays active.
do
  local user = os.getenv("HOME") .. "/.config/hypr/user.lua"
  local f = io.open(user)
  if f then
    f:close()
    local ok, err = pcall(dofile, user)
    if not ok then
      -- Delay: at login the notification daemon is not up yet when the config loads.
      local msg = "user.lua: " .. tostring(err):gsub("'", "")
      hl.timer(function()
        hl.exec_cmd("notify-send -u critical 'just-os: error in your Hyprland config' '" .. msg .. "'")
      end, { timeout = 2000, type = "oneshot" })
    end
  end
end
