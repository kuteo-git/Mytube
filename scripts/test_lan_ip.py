"""Tests for the LAN address boot.sh waits for, and castbridge after it.

At login en0 can hold an address macOS gave itself (169.254.x.x) while DHCP has
not answered. No speaker reaches it: on 2026-12-31 every song cast stayed
loading for five hours. Each case puts a stand-in `ipconfig` first on PATH.
"""
import os
import re
import subprocess
import tempfile

_here = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(_here, "lan-ip.sh")


def _run(address):
    with tempfile.TemporaryDirectory() as d:
        fake = os.path.join(d, "ipconfig")
        with open(fake, "w") as f:
            # The real one prints nothing and exits 1 with no address.
            f.write(f"#!/bin/sh\necho {address}\n" if address else "#!/bin/sh\nexit 1\n")
        os.chmod(fake, 0o755)
        env = dict(os.environ, PATH=f"{d}:{os.environ['PATH']}")
        return subprocess.run(["bash", SCRIPT], capture_output=True, text=True, env=env)


def test_the_house_address_is_given():
    r = _run("10.25.113.151")
    assert (r.returncode, r.stdout.strip()) == (0, "10.25.113.151")


def test_an_address_macos_gave_itself_is_no_address():
    r = _run("169.254.21.144")
    assert (r.returncode, r.stdout.strip()) == (1, "")


def test_no_address_yet_is_no_address():
    r = _run("")
    assert (r.returncode, r.stdout.strip()) == (1, "")


def test_the_startup_scripts_ask_it_and_not_ipconfig():
    for name in ("boot.sh", "dev.sh"):
        with open(os.path.join(_here, name)) as f:
            code = "\n".join(l for l in f if not l.lstrip().startswith("#"))
        assert "lan-ip.sh" in code, name
        assert not re.search(r"ipconfig", code), name
