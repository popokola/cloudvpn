"""Reconcile WireGuard peers with the CloudVPN control plane."""
import datetime
import json
import re
import subprocess
import time
import urllib.error
import urllib.request

INTERFACE = "wg0"
POLL_SECONDS = 5
MAX_OFFLINE_SECONDS = 120


def run(*args, **kwargs):
    return subprocess.run(args, check=True, timeout=10, text=True, **kwargs)


def configure_shaper(rate, device, outbound=False):
    subprocess.run(("tc", "qdisc", "del", "dev", device, "root"), capture_output=True, timeout=10)
    run("tc", "qdisc", "add", "dev", device, "root", "handle", "1:", "htb")
    for slot in range(1, 6):
        class_id = f"1:{slot}"
        client_ip = f"10.77.0.{slot + 1}/32"
        limit = f"{rate}mbit"
        run("tc", "class", "add", "dev", device, "parent", "1:", "classid",
            class_id, "htb", "rate", limit, "ceil", limit, "quantum", "1514")
        queue = ("tc", "qdisc", "add", "dev", device, "parent", class_id, "handle", f"{slot + 10}:")
        try:
            run(*queue, "fq_codel", "limit", "256", capture_output=True)
        except subprocess.CalledProcessError:
            # Keep a short queue on kernels without FQ-CoDel. HTB still enforces the ceiling.
            packets = max(4, min(128, rate * 5 // 3))
            run(*queue, "pfifo", "limit", str(packets))
            if slot == 1:
                print(f"FQ-CoDel indisponible sur {device}. Utilisation d’une file FIFO courte.", flush=True)

        classifier = ("tc", "filter", "add", "dev", device, "protocol", "ip",
                      "parent", "1:", "prio", str(slot))
        if outbound:
            # Mark traffic before NAT so the public interface can still identify its peer.
            mark = hex(0xC100 + slot)
            rule = ("FORWARD", "-i", INTERFACE, "-o", device, "-s", client_ip, "-j", "MARK", "--set-mark", mark)
            if subprocess.run(("iptables", "-t", "mangle", "-C", *rule),
                              capture_output=True, timeout=10).returncode:
                run("iptables", "-t", "mangle", "-A", *rule)
            run(*classifier, "handle", mark, "fw", "classid", class_id)
        else:
            run(*classifier, "u32", "match", "ip", "dst", client_ip, "flowid", class_id)


def configure_limits(rate):
    # HTB enforces the rate. Each peer gets its own queue.
    routes = json.loads(run("ip", "-j", "-4", "route", "show", "default", capture_output=True).stdout)
    configure_shaper(rate, INTERFACE)
    configure_shaper(rate, routes[0]["dev"], outbound=True)


def apply_peers(base, peers):
    configuration = base
    for peer in peers:
        slot, key = peer["slot"], peer["public_key"]
        if not isinstance(slot, int) or slot not in range(1, 6) or not re.fullmatch(r"[A-Za-z0-9+/]{43}=", key):
            raise ValueError("Invalid peer")
        configuration += f"\n[Peer]\nPublicKey = {key}\nAllowedIPs = 10.77.0.{slot + 1}/32, fd77::{slot + 1}/128\n"
    run("wg", "syncconf", INTERFACE, "/dev/stdin", input=configuration, capture_output=True)


def sync(settings, applied):
    request = urllib.request.Request(
        settings["url"] + "?applied=" + applied,
        headers={
            "Authorization": "Bearer " + settings["token"],
            "User-Agent": "CloudVPN-Agent/1.0",
        },
    )
    # A provisioned control-plane URL is fixed. Never forward the bearer token to a redirect.
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args, **kwargs):
            return None

    with urllib.request.build_opener(NoRedirect()).open(request, timeout=8) as response:
        return json.load(response)


def main():
    with open("/etc/cloudvpn/agent.json", encoding="utf-8") as file:
        settings = json.load(file)
    base = run("wg-quick", "strip", INTERFACE, capture_output=True).stdout
    apply_peers(base, [])
    configure_limits(settings["rate_mbps"])
    applied, deadline = "", 0
    while True:
        try:
            desired = sync(settings, applied)
            expires = datetime.datetime.fromisoformat(desired["expires"]).timestamp()
            if expires <= time.time():
                apply_peers(base, [])
                applied = ""
            elif desired["revision"] != applied:
                apply_peers(base, desired["peers"])
                applied = desired["revision"]
            deadline = time.monotonic() + min(MAX_OFFLINE_SECONDS, max(0, expires - time.time()))
        except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
            closed = isinstance(error, urllib.error.HTTPError) and error.code in (404, 410)
            if applied and (closed or time.monotonic() >= deadline):
                apply_peers(base, [])
                applied = ""
            reason = f"HTTP {error.code}" if isinstance(error, urllib.error.HTTPError) else type(error).__name__
            print(f"Synchronisation CloudVPN indisponible ({reason}).", flush=True)
        time.sleep(POLL_SECONDS)


if __name__ == "__main__":
    main()
