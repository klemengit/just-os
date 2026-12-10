-- jos-home fixture of the VM test (tests/vm). The test checks that both
-- are active right after jos sync, without a manual reload.
-- A new key that only this repo adds:
hl.bind("SUPER + F12", hl.dsp.exec_cmd("touch /tmp/jos-vm-marker"))
-- A default key replaced, as a real jos-home does (Super Return for hc-tui):
hl.unbind("SUPER + RETURN")
hl.bind("SUPER + RETURN", hl.dsp.exec_cmd("touch /tmp/jos-vm-marker-return"))
