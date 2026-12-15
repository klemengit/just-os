#!/usr/bin/env python3
"""End-to-end VM test of just-os: install from the ISO, boot, check.

Run it through tests/vm/run (which caps memory and CPU). It drives the
installer wizard with QMP key presses, waits for screens by reading them with
tesseract (OCR), takes screenshots, then runs checks on the installed system
in a foot terminal and over ssh. Writes out/vm-test/<time>/report.html.
"""

import argparse
import base64
import datetime as dt
import html
import http.server
import io
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import threading
import time
from pathlib import Path

from PIL import Image, ImageStat

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
OVMF_CODE = "/usr/share/edk2/x64/OVMF_CODE.4m.fd"
OVMF_VARS = "/usr/share/edk2/x64/OVMF_VARS.4m.fd"

# wizard answers (a throwaway VM)
HOST, USER, PASSWORD = "josvm", "tester", "jostest1"
GIT_NAME, GIT_EMAIL = "VM Tester", "vm@example.com"
DISK = "/dev/vda"
MARKER = "/tmp/jos-vm-marker"
MARKER_RETURN = "/tmp/jos-vm-marker-return"


def log(msg):
    print(f"[{dt.datetime.now():%H:%M:%S}] {msg}", flush=True)


# ---- results -------------------------------------------------------------


class Report:
    def __init__(self, run):
        self.run = run
        self.rows = []  # (group, check, status, detail, shots)
        self.shots = []  # (name, caption)

    def check(self, group, name, ok, detail="", shots=()):
        status = {True: "PASS", False: "FAIL", None: "SKIP"}[ok]
        self.rows.append((group, name, status, str(detail).strip(), list(shots)))
        log(f"{status}  {group}: {name}")
        return ok

    def shot(self, name, caption):
        self.shots.append((name, caption))

    def write(self, meta):
        def img(name):
            p = self.run / name
            if not p.exists():
                return ""
            im = Image.open(p).convert("RGB")
            im.thumbnail((1280, 1280))
            b = io.BytesIO()
            im.save(b, "JPEG", quality=82)
            return "data:image/jpeg;base64," + base64.b64encode(b.getvalue()).decode()

        n = {s: sum(r[2] == s for r in self.rows) for s in ("PASS", "FAIL", "SKIP")}
        rows = []
        for g, name, st, det, shots in self.rows:
            links = " ".join(f'<a href="#{html.escape(s)}">{html.escape(s)}</a>' for s in shots)
            rows.append(
                f'<tr class="{st.lower()}"><td>{html.escape(g)}</td><td>{html.escape(name)}</td>'
                f'<td class="st">{st}</td><td><pre>{html.escape(det)}</pre>{links}</td></tr>'
            )
        figs = [
            f'<figure id="{html.escape(nm)}"><img src="{img(nm)}" alt="{html.escape(nm)}">'
            f"<figcaption>{html.escape(nm)}: {html.escape(cap)}</figcaption></figure>"
            for nm, cap in self.shots
        ]
        meta_html = "".join(f"<li>{html.escape(k)}: {html.escape(str(v))}</li>" for k, v in meta.items())
        page = f"""<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>just-os VM test {html.escape(self.run.name)}</title>
<style>
body {{ font: 15px/1.45 system-ui, sans-serif; margin: 2em auto; max-width: 1300px; padding: 0 1em; color: #222; }}
table {{ border-collapse: collapse; width: 100%; }}
td, th {{ border-bottom: 1px solid #ddd; padding: .35em .5em; text-align: left; vertical-align: top; }}
td.st {{ font-weight: bold; }}
tr.pass td.st {{ color: #1a7f37; }} tr.fail td.st {{ color: #cf222e; }} tr.skip td.st {{ color: #9a6700; }}
pre {{ margin: 0; white-space: pre-wrap; font-size: 12px; max-height: 14em; overflow: auto; }}
figure {{ margin: 1.5em 0; }} img {{ width: 100%; border: 1px solid #ccc; }}
figcaption {{ font-size: 13px; color: #555; }}
</style></head><body>
<h1>just-os VM test</h1>
<p><b>{n['PASS']} passed, {n['FAIL']} failed, {n['SKIP']} skipped</b></p>
<ul>{meta_html}</ul>
<table><tr><th>Area</th><th>Check</th><th>Result</th><th>Detail</th></tr>
{''.join(rows)}
</table>
<h2>Screenshots</h2>
{''.join(figs)}
</body></html>
"""
        out = self.run / "report.html"
        out.write_text(page)
        (self.run / "results.json").write_text(json.dumps(self.rows, indent=1))
        return out, n


# ---- QEMU and QMP ----------------------------------------------------------

SHIFTED = {"!": "1", "@": "2", "#": "3", "$": "4", "%": "5", "^": "6", "&": "7", "*": "8",
           "(": "9", ")": "0", "_": "minus", "+": "equal", "{": "bracket_left",
           "}": "bracket_right", "|": "backslash", ":": "semicolon", '"': "apostrophe",
           "<": "comma", ">": "dot", "?": "slash", "~": "grave_accent"}
PLAIN = {" ": "spc", "-": "minus", "=": "equal", "[": "bracket_left", "]": "bracket_right",
         "\\": "backslash", ";": "semicolon", "'": "apostrophe", ",": "comma", ".": "dot",
         "/": "slash", "`": "grave_accent", "\n": "ret", "\t": "tab"}


class Abort(Exception):
    pass


class VM:
    def __init__(self, run, name, args):
        self.run, self.name, self.args = run, name, args
        self.qmp_path = run / f"qmp-{name}.sock"
        self.proc = None
        self.sock = None
        self.n = 0

    def start(self, iso, disk, vars_fd, ssh_port, net=True):
        nic = (["-netdev", f"user,id=n0,hostfwd=tcp:127.0.0.1:{ssh_port}-:22",
                "-device", "virtio-net-pci,netdev=n0"] if net else ["-nic", "none"])
        cmd = [
            "qemu-system-x86_64", "-name", f"jos-vmtest-{self.name}",
            "-machine", "q35,accel=kvm", "-cpu", "host", "-smp", str(self.args.cpus), "-m", self.args.mem,
            "-drive", f"if=pflash,format=raw,readonly=on,file={OVMF_CODE}",
            "-drive", f"if=pflash,format=raw,file={vars_fd}",
            "-drive", f"file={disk},if=none,id=d0,format=qcow2",
            "-device", "virtio-blk-pci,drive=d0,bootindex=1",
            *nic,
            "-device", "virtio-rng-pci",
            "-device", "virtio-vga,xres=1920,yres=1080",
            "-display", "none", "-no-reboot",
            "-qmp", f"unix:{self.qmp_path},server=on,wait=off",
            "-serial", f"file:{self.run}/serial-{self.name}.log",
        ]
        if iso:
            cmd += ["-drive", f"file={iso},if=none,id=cd,media=cdrom,readonly=on",
                    "-device", "ide-cd,drive=cd,bootindex=2"]
        log(f"QEMU ({self.name}) starts")
        self.proc = subprocess.Popen(cmd, stdout=open(self.run / f"qemu-{self.name}.log", "w"),
                                     stderr=subprocess.STDOUT)
        for _ in range(100):
            if self.qmp_path.exists():
                break
            time.sleep(0.1)
        self.sock = socket.socket(socket.AF_UNIX)
        self.sock.connect(str(self.qmp_path))
        self.f = self.sock.makefile("rw")
        self.f.readline()  # greeting
        self.cmd("qmp_capabilities")

    def cmd(self, execute, **arguments):
        msg = {"execute": execute}
        if arguments:
            msg["arguments"] = arguments
        self.f.write(json.dumps(msg) + "\n")
        self.f.flush()
        while True:
            line = self.f.readline()
            if not line:
                raise RuntimeError("QMP closed")
            r = json.loads(line)
            if "return" in r:
                return r["return"]
            if "error" in r:
                raise RuntimeError(f"QMP {execute}: {r['error']}")

    def alive(self):
        return self.proc and self.proc.poll() is None

    def stop(self):
        if self.alive():
            try:
                self.cmd("quit")
            except Exception:
                pass
            try:
                self.proc.wait(20)
            except subprocess.TimeoutExpired:
                self.proc.kill()

    # screen

    def dump(self, path):
        tmp = self.run / ".dump.ppm"
        self.cmd("screendump", filename=str(tmp))
        Image.open(tmp).save(path)
        tmp.unlink()
        return path

    def grab_until(self, word, timeout):
        """Screenshots as fast as they come (only the changed ones) until OCR finds word."""
        frames, last, end, n = [], None, time.time() + timeout, 0
        while time.time() < end and self.alive():
            n += 1
            f = self.dump(self.run / f".frame-{n:04d}.png")
            b = f.read_bytes()
            if b == last:
                f.unlink()
            else:
                frames.append(f)
                last = b
            if n % 8 == 0 and frames and word in self.text(png=frames[-1])[0]:
                break
            time.sleep(0.2)
        return frames

    def text(self, crop=None, png=None):
        """The screen (or png) as text (tesseract), and the PNG it was read from."""
        png = png or self.dump(self.run / ".screen.png")
        im = Image.open(png).convert("L")
        if crop:
            im = im.crop(crop)
            im = im.resize((im.width * 3, im.height * 3))
        mean = ImageStat.Stat(im).mean[0]
        if mean < 128:  # light text on dark: black on white, faint grey text too
            cut = mean + 25
            im = im.point(lambda v: 0 if v > cut else 255)
        b = io.BytesIO()
        im.save(b, "PNG")
        out = subprocess.run(["tesseract", "-", "-", "--psm", "11"], input=b.getvalue(),
                             capture_output=True).stdout.decode(errors="replace")
        return out, png

    def wait_text(self, words, timeout, crop=None, regex=False):
        """Wait until the screen shows one of words; return (word, text) or (None, text)."""
        end = time.time() + timeout
        text = ""
        while time.time() < end:
            if not self.alive():
                return None, text + "\n(QEMU exited)"
            text, _ = self.text(crop)
            text = " ".join(text.split())  # sparse OCR splits phrases over lines
            for w in words:
                if (re.search(w, text) if regex else w.lower() in text.lower()):
                    return w, text
            time.sleep(1)
        return None, text

    def shot(self, report, name, caption):
        self.dump(self.run / name)
        report.shot(name, caption)
        return name

    # keys

    def key(self, *names, hold=40):
        # paced: QEMU's PS/2 keyboard queue drops keys sent faster than this
        self.cmd("send-key", keys=[{"type": "qcode", "data": k} for k in names], **{"hold-time": hold})
        time.sleep(0.12)

    def combo(self, spec):
        self.key(*spec.split("-"))

    def type(self, s):
        for ch in s:
            if ch.isalpha() and ch.isupper():
                self.key("shift", ch.lower())
            elif ch.isalnum():
                self.key(ch)
            elif ch in SHIFTED:
                self.key("shift", SHIFTED[ch])
            elif ch in PLAIN:
                self.key(PLAIN[ch])
            else:
                raise ValueError(f"cannot type {ch!r}")


# ---- HTTP server for the guest (10.0.2.2 in QEMU user networking) --------------


def serve(root, uploads, files):
    class H(http.server.SimpleHTTPRequestHandler):
        def __init__(self, *a, **k):
            super().__init__(*a, directory=str(root), **k)

        def log_message(self, *a):
            pass

        def do_GET(self):
            name = self.path.lstrip("/")
            if name in files:
                body = files[name].encode()
                self.send_response(200)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            super().do_GET()

        def do_PUT(self):
            name = Path(self.path).name
            n = int(self.headers.get("Content-Length", 0))
            (uploads / name).write_bytes(self.rfile.read(n))
            self.send_response(201)
            self.end_headers()

    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv


def free_port():
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    p = s.getsockname()[1]
    s.close()
    return p


# ---- the test -----------------------------------------------------------------


class Test:
    def __init__(self, args):
        self.args = args
        ts = dt.datetime.now().strftime("%Y%m%d-%H%M%S")
        self.run = REPO / "out" / "vm-test" / ts
        self.run.mkdir(parents=True)
        self.r = Report(self.run)
        self.ssh_port = free_port()
        self.key = self.run / "id_ed25519"
        self.meta = {"run": str(self.run), "started": f"{dt.datetime.now():%Y-%m-%d %H:%M}",
                     "commit": git_rev(), "memory": args.mem}

    # install

    def install(self):
        a, r = self.args, self.r
        self.meta["iso"] = a.iso
        disk = self.run / "disk.qcow2"
        subprocess.run(["qemu-img", "create", "-q", "-f", "qcow2", str(disk), "40G"], check=True)
        shutil.copy(OVMF_VARS, self.run / "OVMF_VARS.fd")
        vm = VM(self.run, "install", a)
        vm.start(a.iso, disk, self.run / "OVMF_VARS.fd", self.ssh_port, net=not a.offline)
        G = "1 Installer"

        def need(*a):  # a wizard screen that is not there stops the install: no typing blind
            if not r.check(*a):
                raise Abort

        try:
            if a.offline:
                self.net_screen_offline(vm, G, need)
            else:
                self.net_screen_online(vm, G, need)
            s = vm.shot(r, "02-disk.png", "disk")
            vm.key("ret")
            w, text = vm.wait_text(["erase", "whole disk"], 30)
            s2 = vm.shot(r, "03-mode.png", "what to do with the disk")
            vm.key("ret")
            need(G, "disk and mode screens", w is not None, text[:400], [s, s2])

            w, text = vm.wait_text(["Computer name"], 30)
            vm.key("ctrl", "u")
            vm.type(HOST)
            vm.key("ret")
            vm.type(USER)
            time.sleep(0.5)
            s = vm.shot(r, "04-names.png", "computer and user name")
            vm.key("ret")
            need(G, "names screen", w is not None, text[:400], [s])

            w, text = vm.wait_text(["Time zone and keyboard"], 30)
            s = vm.shot(r, "05-region.png", "time zone and keyboard")
            vm.key("ret")
            vm.key("ret")
            need(G, "time zone and keyboard screen", w is not None, text[:400], [s])

            w, text = vm.wait_text(["Password for"], 30)
            vm.type(PASSWORD + "\n" + PASSWORD)
            time.sleep(0.5)
            s = vm.shot(r, "06-password.png", "password (same for the disk)")
            vm.key("ret")
            vm.key("ret")
            need(G, "password screen", w is not None, text[:400], [s])

            w, text = vm.wait_text(["Your setup"], 30)
            vm.key("ret")  # no jos-home URL
            vm.type(GIT_NAME + "\n" + GIT_EMAIL)
            time.sleep(0.5)
            s = vm.shot(r, "07-your-setup.png", "Your setup: jos-home URL, git name and email")
            text2, _ = vm.text()
            need(G, "\"Your setup\" screen asks git name and email", w is not None and "git" in text2.lower(),
                    text2[:500], [s])
            vm.key("ret")

            w, text = vm.wait_text(["to start"], 30)
            s = vm.shot(r, "08-summary.png", "summary")
            need(G, "summary lists the git identity", w is not None and GIT_EMAIL in text, text[:800], [s])
            vm.type(DISK + "\n")

            # the install
            t0 = time.time()
            time.sleep(90)
            p = vm.shot(r, "09-progress.png", "install running, 90 s after the confirm")
            w, text = vm.wait_text(["Installed in", "failed after", "install failed"], a.install_timeout)
            done = vm.shot(r, "10-done.png", "end screen")
            mins = (time.time() - t0) / 60
            ok = w == "Installed in"
            times = re.findall(r"Step \d\d-[\w.-]+ (?:\d+m )?[\dO@]+s", text)
            r.check("2 Install", f"install completes ({mins:.0f} min)", ok, text[:1500], [p, done])
            r.check("2 Install", "step times shown on the end screen", ok and len(times) >= 5,
                    f"{len(times)} step lines with a time", [done])
            if not ok:
                return False
            vm.key("r")
            try:
                vm.proc.wait(180)
                r.check("2 Install", "r reboots (VM resets)", True)
            except subprocess.TimeoutExpired:
                r.check("2 Install", "r reboots (VM resets)", False, "QEMU still running after 180 s")
            return True
        except Abort:
            return False
        finally:
            vm.stop()

    def net_screen_offline(self, vm, G, need):
        """No network card: the wizard must offer to go on without a network."""
        r = self.r
        w, text = vm.wait_text(["without a network"], 300)
        time.sleep(3)
        s = vm.shot(r, "01-network.png", "network screen of the offline ISO, no network card")
        need(G, "ISO boots into the wizard; the network screen offers to continue without one",
             w is not None, text[:600], [s])
        vm.key("ret")
        w, text = vm.wait_text(["vda"], 30)
        need(G, "Enter goes on to the disk screen without a network", w is not None, text[:600])

    def net_screen_online(self, vm, G, need):
        r = self.r
        # The network screen is up for about a second when the cable works:
        # grab frames fast, read them afterwards.
        frames = vm.grab_until("vda", 300)
        net = None
        for f in reversed(frames[-40:]):
            t, _ = vm.text(png=f)
            if "Install just" in t and ("1/7" in t or "etwork" in t or "nline" in t):
                net = f
                break
        first = "01-network.png"
        if net:
            shutil.copy(net, self.run / first)
            r.shot(first, "network screen (goes on by itself when online)")
        for f in frames:
            f.unlink()
        w, text = vm.wait_text(["vda"], 10)
        need(G, "ISO boots into the wizard, text readable (OCR finds the title and disk)", w is not None,
             text[:600])
        r.check(G, "network screen: online by itself with the cable (no Wi-Fi asked)", net is not None,
                "network screen seen, then the disk screen without a key press" if net
                else "network screen not caught (passed in under a frame)", [first] if net else [])

    # after the install

    def ssh(self, cmd, timeout=60, env=False):
        pre = ""
        if env:  # what a terminal in the Hyprland session has
            pre = ('export XDG_RUNTIME_DIR=/run/user/$(id -u); '
                   'export HYPRLAND_INSTANCE_SIGNATURE=$(ls -t $XDG_RUNTIME_DIR/hypr | head -n 1); '
                   'export WAYLAND_DISPLAY=wayland-1; ')
        full = ["ssh", "-F", "/dev/null", "-i", str(self.key), "-p", str(self.ssh_port),
                "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null",
                "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "IdentitiesOnly=yes",
                "-o", "LogLevel=ERROR", f"{USER}@127.0.0.1", pre + cmd]
        try:
            p = subprocess.run(full, capture_output=True, text=True, timeout=timeout)
            return p.returncode, (p.stdout + p.stderr).strip()
        except subprocess.TimeoutExpired as e:
            return 124, f"(timed out after {timeout} s) {e.stdout or ''}"

    def booted(self, base):
        a, r = self.args, self.r
        disk = self.run / "post.qcow2"
        subprocess.run(["qemu-img", "create", "-q", "-f", "qcow2", "-F", "qcow2", "-b", str(base),
                        str(disk)], check=True)
        if not (self.run / "OVMF_VARS.fd").exists():
            shutil.copy(Path(base).parent / "OVMF_VARS.fd", self.run / "OVMF_VARS.fd")
        subprocess.run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "jos-vmtest",
                        "-f", str(self.key)], check=True)
        uploads = self.run / "guest"
        uploads.mkdir()
        www = self.run / "www"
        fixture_repo(www / "fixture-home.git")
        files = {"stage1.sh": (HERE / "guest" / "stage1.sh").read_text(), "pw": PASSWORD + "\n",
                 "id.pub": (self.key.with_suffix(".pub")).read_text()}
        srv = serve(www, uploads, files)
        url = f"http://10.0.2.2:{srv.server_address[1]}"

        vm = VM(self.run, "boot", a)
        vm.start(None, disk, self.run / "OVMF_VARS.fd", self.ssh_port)
        G = "3 First boot"
        try:
            w, text = vm.wait_text(["Password"], 240)
            s = vm.shot(r, "11-unlock.png", "disk unlock (LUKS) at boot")
            r.check(G, "boot shows the disk password box", w is not None, text[:300], [s])
            if w is None:
                return
            vm.type(PASSWORD + "\n")
            w, text = vm.wait_text([r"\d\d:\d\d"], 240, crop=(0, 0, 1920, 32), regex=True)
            time.sleep(5)
            s = vm.shot(r, "12-desktop.png", "Hyprland desktop after unlock (autologin)")
            r.check(G, "unlock, autologin, Hyprland with the bar", w is not None, text[:200], [s])
            if w is None:
                return

            vm.combo("meta_l-ret")
            time.sleep(4)
            vm.type(f"curl -fsSo /tmp/s1 {url}/stage1.sh && bash /tmp/s1 {url}\n")
            log("stage 1 runs in the VM's terminal")
            end = time.time() + a.stage_timeout
            while time.time() < end and not (uploads / "stage1.log").exists() and vm.alive():
                time.sleep(3)
            s = vm.shot(r, "13-terminal.png", "foot terminal after stage 1 (jos sync, jos extras add ssh)")
            stage = (uploads / "stage1.log").read_text() if (uploads / "stage1.log").exists() else ""
            if not stage:
                r.check("5 jos sync", "stage 1 in the terminal finished", False,
                        f"no log within {a.stage_timeout} s", [s])
            # the bind of the fixture, by key press, before anything else happens
            vm.combo("meta_l-f12")
            time.sleep(2)
            self.checks(stage, uploads, s, vm)
        finally:
            self.meta["guest log"] = str(uploads / "stage1.log")
            vm.stop()
            srv.shutdown()

    def checks(self, stage, uploads, term_shot, vm):
        r = self.r
        res = dict(re.findall(r"RESULT (\w+)=(\d+)", stage))

        def section(name):
            m = re.search(rf"== {re.escape(name)}.*?\n(.*?)(?=\n== |\Z)", stage, re.S)
            return m.group(1).strip() if m else ""

        # 4 git identity
        G = "4 Git identity"
        rc, out = self.ssh("git config --global user.name; git config --global user.email")
        r.check(G, f"git config --global user.name/email = {GIT_NAME} <{GIT_EMAIL}>",
                out.splitlines()[-2:] == [GIT_NAME, GIT_EMAIL], out)
        r.check(G, "jos extras add --commit commits with it", f"commit: {GIT_NAME} <{GIT_EMAIL}>" in stage,
                section("jos extras add ssh --commit"), [term_shot])

        # 5 jos sync
        G = "5 jos sync"
        r.check(G, "jos sync URL of the fixture jos-home exits 0", res.get("sync") == "0",
                section("jos sync"), [term_shot])
        r.check(G, "user.lua is linked into jos-home", "jos-home/home/.config/hypr/user.lua" in stage,
                re.search(r"user.lua -> .*", stage).group(0) if "user.lua ->" in stage else "")
        binds = uploads / "binds-after-sync.json"
        found, ret = "", []
        if binds.exists():
            try:
                for b in json.loads(binds.read_text() or "[]"):
                    if b.get("key") == "F12" and MARKER in json.dumps(b):
                        found = json.dumps(b)
                    if b.get("key", "").lower() == "return" and b.get("modmask") == 64:
                        ret.append(json.dumps(b))
            except json.JSONDecodeError as e:
                r.check(G, "hyprctl binds -j parses", False, str(e))
        r.check(G, "SUPER+F12 bind of user.lua in hyprctl binds right after sync (no manual reload)",
                bool(found), found or "not in hyprctl binds -j taken right after jos sync")
        rc, out = self.ssh(f"test -e {MARKER} && echo marker-present || echo marker-missing")
        r.check(G, "pressing SUPER+F12 runs the bind (marker file appears)", "marker-present" in out, out)
        # the user's real case: user.lua unbinds a default key and binds it again
        r.check(G, "SUPER+RETURN in hyprctl binds right after sync runs the marker, not foot (unbind + bind)",
                any(MARKER_RETURN in b for b in ret) and not any("foot" in b for b in ret),
                "\n".join(ret) or "no SUPER+RETURN bind in hyprctl binds -j")
        # no terminal open, so the default bind would open one
        self.ssh("pkill -x foot; sleep 1", env=True)
        vm.combo("meta_l-ret")
        time.sleep(3)
        s = vm.shot(r, "15-super-return.png", "after Super+Return with the fixture's user.lua")
        rc, out = self.ssh(f"test -e {MARKER_RETURN} && echo marker-present || echo marker-missing; "
                           "echo foot-windows=$(hyprctl clients -j | grep -c '\"class\": \"foot\"')", env=True)
        r.check(G, "pressing Super+Return runs the marker and opens no foot window",
                "marker-present" in out and "foot-windows=0" in out, out, [s])
        r.check(G, "hyprctl configerrors empty after sync", section("hyprctl configerrors").strip() == "",
                section("hyprctl configerrors") or "(empty)")

        # 6 ssh
        G = "6 ssh extra"
        r.check(G, "jos extras add ssh exits 0 on a fresh install", res.get("extras") == "0",
                section("jos extras add ssh --commit"), [term_shot])
        rc, out = self.ssh("echo login-ok")
        r.check(G, "ssh login from the host (QEMU port forward, source 10.0.2.2) works",
                "login-ok" in out, out)
        if "login-ok" not in out:
            for g, n in [("6 ssh extra", "sshd active, firewall rule"), ("7 Browser", "BROWSER checks"),
                         ("8 self-update", "jos self-update --dry-run")]:
                r.check(g, n, None, "no ssh login")
            return
        rc, out = self.ssh("systemctl is-active sshd; ls /etc/ssh/ssh_host_*_key.pub")
        r.check(G, "sshd active, host keys present", out.startswith("active") and "ed25519" in out, out)
        rc, out = self.ssh(f"echo {PASSWORD} | sudo -S -p '' ufw status")
        rules = [l for l in out.splitlines() if l.startswith("22/tcp")]
        r.check(G, "ufw allows 22/tcp from private nets and tailscale0",
                len(rules) >= 4 and "tailscale0" in out, out)

        if self.args.offline:
            self.offline_checks()

        # 7 browser
        G = "7 Browser and gh"
        rc, out = self.ssh("bash -lic 'echo BROWSER=$BROWSER' 2>/dev/null")
        r.check(G, "BROWSER=jos-open in a login shell", "BROWSER=jos-open" in out, out)
        rc, out = self.ssh("s=${EPOCHREALTIME/./}; timeout 20 bash -lic '$BROWSER https://example.com'; "
                           "rc=$?; e=${EPOCHREALTIME/./}; echo rc=$rc ms=$(((e - s) / 1000))",
                           env=True, timeout=40)
        secs = int(m.group(1)) / 1000 if (m := re.search(r"ms=(\d+)", out)) else 99
        time.sleep(3)
        s = vm.shot(r, "14-browser.png", "screen after $BROWSER https://example.com")
        r.check(G, "$BROWSER https://example.com returns at once (< 2 s)", "rc=0" in out and secs < 2,
                out, [s])
        rc, out = self.ssh("timeout 20 gh auth status; echo rc=$?", timeout=40)
        r.check(G, "gh auth status says not logged in, does not hang", "rc=124" not in out
                and "not logged" in out.lower(), out)

        # 8 self-update
        G = "8 jos self-update"
        rc, out = self.ssh("timeout 120 jos self-update --dry-run; echo rc=$?", env=True, timeout=150)
        hung = "rc=124" in out or rc == 124
        r.check(G, "jos self-update --dry-run ends and prints its plan (clone or pull of the checkout)",
                not hung and "rc=0" in out and re.search(r"(?m)^(clone|pull) ", out) is not None, out)
        # The real thing, not logged in to gh: just-os is public, so the pull
        # works. Without a terminal sudo may stop it, but it must never hang.
        rc, out = self.ssh("timeout 120 jos self-update; echo rc=$?", env=True, timeout=150)
        hung = "rc=124" in out or rc == 124
        r.check(G, "jos self-update without a gh login ends and does not ask for one",
                not hung and "gh auth login" not in out, out)

    def offline_checks(self):
        """What an install without a network must leave behind (the VM is online again now)."""
        r, G = self.r, "9 Offline install"
        rc, out = self.ssh("cat /etc/pacman.d/mirrorlist; grep -rn jos-offline /etc/pacman.conf /etc/fstab; "
                           "ls -d /mnt/jos-offline 2>&1")
        r.check(G, "normal mirrors are back, nothing points at the stick",
                "Server = https://" in out and "file://" not in out and "No such file" in out
                and "conf:" not in out and "fstab:" not in out, out)
        rc, out = self.ssh("pacman -Q yay-bin claude-code brave-origin-bin omasnap-bin limine-snapper-sync")
        r.check(G, "the AUR packages are installed", rc == 0, out)
        rc, out = self.ssh("cd ~/.local/share/just-os && git remote get-url origin && git log -1 --format=%h && "
                           "git status --short --branch")
        r.check(G, "just-os checkout from the ISO, origin is GitHub",
                rc == 0 and "https://github.com/klemengit/just-os" in out, out)
        rc, out = self.ssh(f"echo {PASSWORD} | sudo -S -p '' pacman -Sy 2>&1 | tail -n 5", timeout=180)
        r.check(G, "pacman -Sy from the normal mirrors works", "error" not in out.lower() and "core" in out, out)

    def go(self):
        a = self.args
        try:
            if a.reuse:
                base = Path(a.reuse).resolve() / "disk.qcow2"
                self.meta["reused install"] = str(base)
                self.r.check("1 Installer", "install", None, f"reused {base}")
                self.booted(base)
            elif self.install():
                self.booted(self.run / "disk.qcow2")
        except Exception as e:
            self.r.check("test", "test driver error", False, repr(e))
            raise
        finally:
            self.meta["ended"] = f"{dt.datetime.now():%Y-%m-%d %H:%M}"
            out, n = self.r.write(self.meta)
            if not a.keep:
                for f in ("disk.qcow2", "post.qcow2"):
                    (self.run / f).unlink(missing_ok=True)
            log(f"report: {out}  ({n['PASS']} pass, {n['FAIL']} fail, {n['SKIP']} skip)")
        return 1 if n["FAIL"] else 0


def git_rev():
    return subprocess.run(["git", "-C", str(REPO), "describe", "--always", "--dirty"],
                          capture_output=True, text=True).stdout.strip()


def fixture_repo(bare):
    """The fixture jos-home as a bare repo, served over plain HTTP (git's dumb protocol)."""
    work = bare.parent / "fixture-home"
    shutil.copytree(HERE / "fixture-home", work)
    env = dict(os.environ, GIT_AUTHOR_NAME="jos vm test", GIT_AUTHOR_EMAIL="vmtest@localhost",
               GIT_COMMITTER_NAME="jos vm test", GIT_COMMITTER_EMAIL="vmtest@localhost")
    for c in (["init", "-q", "-b", "main"], ["add", "-A"], ["commit", "-q", "-m", "fixture"]):
        subprocess.run(["git", "-C", str(work), *c], check=True, env=env)
    subprocess.run(["git", "clone", "-q", "--bare", str(work), str(bare)], check=True)
    subprocess.run(["git", "-C", str(bare), "update-server-info"], check=True)


def main():
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--iso", help="ISO (default: newest out/just-os-*.iso)")
    p.add_argument("--keep", action="store_true", help="keep the VM disks (for --reuse)")
    p.add_argument("--reuse", metavar="RUNDIR", help="skip the install: boot the disk of an earlier --keep run")
    p.add_argument("--mem", default="8G", help="VM memory (default 8G; the package download "
                   "during the questions needs 6 GiB free)")
    p.add_argument("--cpus", type=int, default=4)
    p.add_argument("--install-timeout", type=int, default=3600)
    p.add_argument("--stage-timeout", type=int, default=900)
    p.add_argument("--offline", action="store_true", help="no network card during the install "
                   "(on by itself for a just-os-offline-*.iso)")
    a = p.parse_args()
    if not a.reuse:
        if not a.iso:
            isos = sorted((REPO / "out").glob("just-os-*-x86_64.iso"), key=lambda f: f.stat().st_mtime)
            if not isos:
                sys.exit("no ISO in out/: build one (install/make-iso) or pass --iso")
            a.iso = str(isos[-1])
        a.offline = a.offline or Path(a.iso).name.startswith("just-os-offline-")
        log(f"ISO {a.iso}" + (" (installed without a network)" if a.offline else ""))
    sys.exit(Test(a).go())


if __name__ == "__main__":
    main()
