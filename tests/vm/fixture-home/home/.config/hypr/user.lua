-- jos-home fixture of the VM test (tests/vm): one bind that only this
-- repo adds. The test checks that it is active right after jos sync.
hl.bind("SUPER + F12", hl.dsp.exec_cmd("touch /tmp/jos-vm-marker"))
