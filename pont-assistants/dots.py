"""Local control for the Jasette server's existing Dots worker."""
import json
import os
from pathlib import Path
import socket
import subprocess
import sys


def commande(base, cmd, **options):
    with socket.socket(socket.AF_UNIX) as client:
        client.settimeout(120 if cmd != "status" else 3)
        client.connect(str(base / "dots.sock"))
        client.sendall(json.dumps(dict(cmd=cmd, **options)).encode() + b"\n")
        with client.makefile("rb") as response:
            return json.loads(response.readline(1024))


def main(base, action):
    if action == "deconnecter":
        return 0 if commande(base, "dots_logout").get("ok") else 1
    if action != "connecter":
        return 1
    if commande(base, "status").get("ready"):
        return 2
    helper = Path(__file__).resolve().parent / "jasette-connexion-dots.py"
    login = subprocess.run(
        [sys.executable, str(helper), "--dots"],
        env=dict(os.environ, JASETTE_DOTS_SERVER=socket.gethostname()),
        stdout=subprocess.PIPE, check=True,
    )
    if not login.stdout.strip():
        return 3
    session = json.loads(login.stdout)["session"]
    return 0 if commande(base, "dots_login", session=session).get("ok") else 1


if __name__ == "__main__":
    try:
        sys.exit(main(Path(sys.argv[1]), sys.argv[2]))
    except Exception:
        # Never display the session or echo a provider response.
        sys.exit(1)
