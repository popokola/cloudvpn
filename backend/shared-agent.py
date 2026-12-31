"""Reconcile WireGuard peers with the CloudVPN control plane."""
import datetime
import json
import pathlib
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request

INTERFACE = "wg0"
IPV4_PREFIX = "10.77.0"
IPV6_PREFIX = "fd77"
POLL_SECONDS = 5
MAX_OFFLINE_SECONDS = 120
PUBLIC_IDLE_SECONDS = 180
KEY_PATTERN = re.compile(r"[A-Za-z0-9+/]{43}=")


def run(*args, **kwargs):
    return subprocess.run(args, check=True, timeout=10, text=True, **kwargs)


def configure_shaper(rate, capacity, device, outbound=False):
    subprocess.run(("tc", "qdisc", "del", "dev", device, "root"), capture_output=True, timeout=10)
    run("tc", "qdisc", "add", "dev", device, "root", "handle", "1:", "htb")
    limit = f"{round(rate * 1000)}kbit"
    for slot in range(1, capacity + 1):
        class_id = f"1:{slot}"
        client_ip = f"{IPV4_PREFIX}.{slot + 1}/32"
        run("tc", "class", "add", "dev", device, "parent", "1:", "classid",
            class_id, "htb", "rate", limit, "ceil", limit, "quantum", "1514")
        queue = ("tc", "qdisc", "add", "dev", device, "parent", class_id, "handle", f"{slot + 10}:")
        try:
            run(*queue, "fq_codel", "limit", "256", capture_output=True)
        except subprocess.CalledProcessError:
            # Keep a short queue on kernels without FQ-CoDel. HTB still enforces the ceiling.
            packets = max(4, min(128, int(rate * 5 // 3)))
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


def configure_limits(rate, capacity, attached):
    # HTB enforces the rate. Each peer gets its own queue.
    configure_shaper(rate, capacity, INTERFACE)
    if attached:
        # Police encrypted-tunnel uploads after decryption on the dedicated interface.
        # An attached host's WAN qdisc may already serve other applications.
        run("tc", "qdisc", "replace", "dev", INTERFACE, "clsact")
        limit = f"{round(rate * 1000)}kbit"
        burst = str(max(2048, round(rate * 1250)))
        for slot in range(1, capacity + 1):
            run("tc", "filter", "replace", "dev", INTERFACE, "ingress", "protocol", "ip", "pref", str(slot),
                "handle", "1", "flower", "src_ip", f"{IPV4_PREFIX}.{slot + 1}/32", "skip_hw",
                "action", "police", "rate", limit, "burst", burst, "conform-exceed", "drop/ok")
        return
    routes = json.loads(run("ip", "-j", "-4", "route", "show", "default", capture_output=True).stdout)
    configure_shaper(rate, capacity, routes[0]["dev"], outbound=True)


def apply_peers(base, peers, capacity):
    configuration = base
    for peer in peers:
        slot, key = peer["slot"], peer["public_key"]
        if not isinstance(slot, int) or slot not in range(1, capacity + 1) or not KEY_PATTERN.fullmatch(key):
            raise ValueError("Invalid peer")
        configuration += f"\n[Peer]\nPublicKey = {key}\nAllowedIPs = {IPV4_PREFIX}.{slot + 1}/32, {IPV6_PREFIX}::{slot + 1}/128\n"
    run("wg", "syncconf", INTERFACE, "/dev/stdin", input=configuration, capture_output=True)


def forget_flows(source):
    result = subprocess.run(
        ("conntrack", "-D", "-f", "ipv4", "--orig-src", source),
        capture_output=True, timeout=10, text=True, env={"LC_ALL": "C", "PATH": "/usr/sbin:/usr/bin"},
    )
    if result.returncode and not (result.returncode == 1 and " 0 flow entries have been deleted" in result.stderr):
        result.check_returncode()


def reconcile(base, before, after, capacity, public):
    if public:
        next_keys = {peer["public_key"] for peer in after}
        retained = [peer for peer in before if peer["public_key"] in next_keys]
        if len(retained) != len(before):
            apply_peers(base, retained, capacity)
            for peer in before:
                if peer["public_key"] not in next_keys:
                    forget_flows(f'{IPV4_PREFIX}.{peer["slot"] + 1}')
    apply_peers(base, after, capacity)


def idle_peers(installed_since):
    if not installed_since:
        return []
    now = time.time()
    handshakes = dict(
        line.split() for line in run("wg", "show", INTERFACE, "latest-handshakes", capture_output=True).stdout.splitlines()
    )
    return [
        key for key, since in installed_since.items()
        if key in handshakes and now - max(since, int(handshakes[key])) >= PUBLIC_IDLE_SECONDS
    ]


def sync(settings, applied, expired=None, limits=None):
    request = urllib.request.Request(
        settings["url"] + "?applied=" + applied,
        data=None if expired is None else json.dumps({"expired": expired, "limits": limits}).encode(),
        headers={
            "Authorization": "Bearer " + settings["token"],
            "User-Agent": "CloudVPN-Agent/1.0",
            "Content-Type": "application/json",
        },
    )
    # A provisioned control-plane URL is fixed. Never forward the bearer token to a redirect.
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args, **kwargs):
            return None

    with urllib.request.build_opener(NoRedirect()).open(request, timeout=8) as response:
        return json.load(response)


def main():
    global INTERFACE, IPV4_PREFIX, IPV6_PREFIX
    settings_path = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "/etc/cloudvpn/agent.json")
    with settings_path.open(encoding="utf-8") as file:
        settings = json.load(file)
    attached = settings.get("attached", False)
    if attached:
        INTERFACE, IPV4_PREFIX, IPV6_PREFIX = "cvpn-public", "10.78.0", "fd78"
    public = settings.get("public_slots", 0) > 0
    capacity = settings["public_slots"] if public else 5
    base = run("wg-quick", "strip", INTERFACE, capture_output=True).stdout
    apply_peers(base, [], capacity)
    if public:
        forget_flows(f"{IPV4_PREFIX}.0/24")
    configure_limits(settings["rate_mbps"], capacity, attached)
    limits = {"public_slots": capacity, "rate_mbps": settings["rate_mbps"]}
    applied, deadline = "", 0
    installed, installed_since = [], {}
    while True:
        try:
            desired = sync(settings, applied, idle_peers(installed_since) if public else None, limits)
            expires = datetime.datetime.fromisoformat(desired["expires"]).timestamp()
            if expires <= time.time():
                reconcile(base, installed, [], capacity, public)
                applied, installed, installed_since = "", [], {}
            elif desired["revision"] != applied or (public and desired["limits"] != limits):
                if public and desired["limits"] != limits:
                    # Keep clients off the interface while rebuilding traffic controls.
                    reconcile(base, installed, [], capacity, public)
                    installed, applied, limits = [], "", None
                    capacity = desired["limits"]["public_slots"]
                    configure_limits(desired["limits"]["rate_mbps"], capacity, attached)
                    limits = desired["limits"]
                reconcile(base, installed, desired["peers"], capacity, public)
                installed = desired["peers"]
                if public:
                    now = time.time()
                    installed_since = {
                        peer["public_key"]: installed_since.get(peer["public_key"], now)
                        for peer in installed
                    }
                applied = desired["revision"]
            deadline = time.monotonic() + min(MAX_OFFLINE_SECONDS, max(0, expires - time.time()))
        except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
            closed = isinstance(error, urllib.error.HTTPError) and error.code in (404, 410)
            if attached and closed:
                apply_peers(base, [], capacity)
                settings_path.with_name("detached").touch()
                run("systemctl", "--no-block", "disable", "--now", f"wg-quick@{INTERFACE}.service")
                return
            if applied and (closed or time.monotonic() >= deadline):
                reconcile(base, installed, [], capacity, public)
                applied, installed, installed_since = "", [], {}
            reason = f"HTTP {error.code}" if isinstance(error, urllib.error.HTTPError) else type(error).__name__
            print(f"Synchronisation CloudVPN indisponible ({reason}).", flush=True)
        time.sleep(POLL_SECONDS)


if __name__ == "__main__":
    main()
