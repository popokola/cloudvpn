#!/bin/bash
set -euo pipefail
umask 077

dir=/etc/cloudvpn-attached
interface=cvpn-public
unit="wg-quick@$interface.service"
config="/etc/wireguard/$interface.conf"

fail() { printf '%s\n' "$*" >&2; exit 1; }

firewall_unit=cloudvpn-attached-firewall.service
agent_unit=cloudvpn-attached-agent.service

install_services() {
    cat > "$dir/firewall.sh" <<'FIREWALL'
#!/bin/bash
set -euo pipefail
umask 077
dir=/etc/cloudvpn-attached
interface=cvpn-public
subnet=10.78.0.0/24
chain=CVPN_ATTACHED_OUT4
port=$(cat "$dir/port")
v4() { iptables -w "$@"; }
v6() { ip6tables -w "$@"; }

down() {
    [[ -f $dir/wan ]] || return 0
    local wan peer peers
    wan=$(cat "$dir/wan")
    # Keep the interface isolated if the firewall service stops before WireGuard.
    if ip link show "$interface" >/dev/null 2>&1; then
        peers=$(wg show "$interface" peers) || return
        while IFS= read -r peer; do
            [[ -z $peer ]] || wg set "$interface" peer "$peer" remove || return
        done <<< "$peers"
    fi
    v6 -D INPUT -i "$interface" -j DROP || true
    v6 -D FORWARD -i "$interface" -j DROP || true
    v6 -D FORWARD -o "$interface" -j DROP || true
    v4 -D INPUT -i "$interface" -j DROP || true
    v4 -D FORWARD -i "$interface" -j "$chain" || true
    v4 -D FORWARD -o "$interface" -j DROP || true
    v4 -D INPUT -i "$wan" -p udp --dport "$port" -m comment --comment "$interface" -j ACCEPT || true
    v4 -D FORWARD -i "$wan" -o "$interface" -d "$subnet" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT || true
    v4 -t nat -D POSTROUTING -o "$wan" -s "$subnet" -m comment --comment "$interface" -j MASQUERADE || true
    if [[ -f $dir/routing ]]; then
        ip -4 rule del priority 10000 iif "$interface" from "$subnet" lookup main || true
        rm -f -- "$dir/routing"
    fi
    if [[ -f $dir/wan-forwarding && -w /proc/sys/net/ipv4/conf/$wan/forwarding ]]; then
        cat "$dir/wan-forwarding" > "/proc/sys/net/ipv4/conf/$wan/forwarding"
    fi
    rm -f -- "$dir/wan" "$dir/wan-forwarding"
    v4 -F "$chain" || true
    v4 -X "$chain" || true
}

if [[ $1 == down ]]; then
    down
    exit
fi
wan=$(python3 - <<'PY'
import json
import subprocess

def ip(*arguments):
    return json.loads(subprocess.check_output(["ip", "-j", *arguments]))

routes = ip("-4", "route", "show", "table", "main", "default")
interface = routes[0].get("dev") if routes else None
if not interface or ip("-d", "link", "show", "dev", interface)[0].get("linkinfo", {}).get("info_kind") == "wireguard":
    raise SystemExit("Une route IPv4 de sortie indépendante de WireGuard est requise.")
print(interface)
PY
)
# Reserve our own chain before installing any rule. Clean only rules belonging to this interface.
v4 -N "$chain"
trap down ERR
printf '%s\n' "$wan" > "$dir/wan"
v4 -I INPUT -i "$interface" -j DROP
v4 -I INPUT -i "$wan" -p udp --dport "$port" -m comment --comment "$interface" -j ACCEPT
v6 -I INPUT -i "$interface" -j DROP
v6 -I FORWARD -i "$interface" -j DROP
v6 -I FORWARD -o "$interface" -j DROP
for subnet_blocked in 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/3; do
    v4 -A "$chain" -d "$subnet_blocked" -j DROP
done
v4 -A "$chain" -s "$subnet" -o "$wan" -j ACCEPT
v4 -A "$chain" -j DROP
v4 -I FORWARD -o "$interface" -j DROP
v4 -I FORWARD -i "$wan" -o "$interface" -d "$subnet" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
v4 -I FORWARD -i "$interface" -j "$chain"
v4 -t nat -A POSTROUTING -o "$wan" -s "$subnet" -m comment --comment "$interface" -j MASQUERADE
# Only CloudVPN client packets should bypass a private tunnel's policy routing.
ip -4 rule add priority 10000 iif "$interface" from "$subnet" lookup main
touch "$dir/routing"
if [[ $(cat "/proc/sys/net/ipv4/conf/$wan/forwarding") == 0 ]]; then
    printf '0\n' > "$dir/wan-forwarding"
    printf '1\n' > "/proc/sys/net/ipv4/conf/$wan/forwarding"
fi
printf '1\n' > "/proc/sys/net/ipv4/conf/$interface/forwarding"
trap - ERR
FIREWALL

    cat > "/etc/systemd/system/$firewall_unit" <<'UNIT'
[Unit]
After=wg-quick@cvpn-public.service
BindsTo=wg-quick@cvpn-public.service
PartOf=wg-quick@cvpn-public.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/bash /etc/cloudvpn-attached/firewall.sh up
ExecStopPost=/bin/bash /etc/cloudvpn-attached/firewall.sh down
UNIT

    cat > "/etc/systemd/system/$agent_unit" <<'UNIT'
[Unit]
After=network-online.target wg-quick@cvpn-public.service cloudvpn-attached-firewall.service
Wants=network-online.target
BindsTo=wg-quick@cvpn-public.service cloudvpn-attached-firewall.service
PartOf=wg-quick@cvpn-public.service

[Service]
Type=simple
ExecStart=/usr/bin/python3 /etc/cloudvpn-attached/agent.py /etc/cloudvpn-attached/agent.json
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=wg-quick@cvpn-public.service
UNIT
}

start_services() {
    systemctl daemon-reload
    systemctl enable "$agent_unit"
    systemctl enable --now "$unit"
    systemctl start "$agent_unit"
}

repair_attachment() {
    [[ -f $dir/agent.json && -f $dir/agent.py && -f $dir/firewall.sh && -f $config && ! -e $dir/detached ]] ||
        fail "Aucune installation CloudVPN rattachée à réparer."
    if ! systemctl stop "$unit" && ip link show "$interface" >/dev/null 2>&1; then
        fail "Impossible d’arrêter l’interface CloudVPN pour la réparer."
    fi
    if [[ -f $dir/wan ]]; then
        /bin/bash "$dir/firewall.sh" down
    fi
    sed -i \
        -e '\|^PostUp = /bin/bash /etc/cloudvpn-attached/firewall[.]sh up$|d' \
        -e '\|^PostDown = /bin/bash /etc/cloudvpn-attached/firewall[.]sh down$|d' \
        "$config"
    install_services
    start_services
    printf '%s\n' "Installation CloudVPN réparée. Vérifie que le VPS apparaît comme prêt dans le dashboard."
}

uninstall_attachment() {
    [[ $1 =~ ^cvpn-[a-z0-9-]+$ && -f $dir/agent.json ]] ||
        fail "Ce rattachement CloudVPN est absent."
    python3 - "$dir/agent.json" "$1" <<'PY' || fail "Cette commande correspond à un autre VPS rattaché."
import json
import sys
from urllib.parse import urlsplit

with open(sys.argv[1]) as settings:
    path = urlsplit(json.load(settings)["url"]).path
sys.exit(path != "/api/shared-agent/" + sys.argv[2])
PY
    systemctl stop "$agent_unit"
    systemctl stop "$unit"
    if [[ -f $dir/wan ]]; then
        /bin/bash "$dir/firewall.sh" down
    fi
    if ip link show "$interface" >/dev/null 2>&1; then
        fail "L’interface CloudVPN est encore active."
    fi
    systemctl disable "$agent_unit" "$unit"
    rm -f -- "$config" "/etc/systemd/system/$agent_unit" "/etc/systemd/system/$firewall_unit"
    rm -rf -- "$dir"
    systemctl daemon-reload
    printf '%s\n' "Installation CloudVPN retirée de ce VPS."
}

[[ $EUID -eq 0 ]] || fail "L’installateur doit être exécuté avec les droits root."
command -v apt-get >/dev/null && command -v systemctl >/dev/null && [[ -d /run/systemd/system ]] ||
    fail "Un VPS Debian ou Ubuntu avec systemd est requis."

# Prevent parallel setup and preserve any pre-existing interface or installation.
exec 9>/run/lock/cloudvpn-attached.lock
flock -n 9 || fail "Une installation CloudVPN est déjà en cours."
if [[ ${1:-} == --repair ]]; then
    repair_attachment
    exit
fi
if [[ ${1:-} == --uninstall ]]; then
    [[ $# -eq 2 ]] || fail "Identifiant du rattachement requis."
    uninstall_attachment "$2"
    exit
fi
[[ $# -eq 0 ]] || fail "Argument d’installation inconnu."

IFS= read -r enrollment
IFS= read -r token
IFS= read -r port
[[ $enrollment == https://* && $token =~ ^[0-9a-f]{64}$ && $port =~ ^[0-9]{1,5}$ ]] || fail "Commande de rattachement invalide."
[[ $port -ge 1 && $port -le 65535 ]] || fail "Port WireGuard invalide."
if [[ -f $dir/detached ]]; then
    systemctl stop "$unit"
else
    [[ ! -e $dir && ! -e $config && ! -e /etc/systemd/system/cloudvpn-attached-agent.service ]] ||
        fail "Ce VPS a déjà une installation CloudVPN. Si elle vient d’être détachée, attends l’arrêt de son agent."
fi

export DEBIAN_FRONTEND=noninteractive
apt-get -o Acquire::Retries=3 update
apt-get -o Acquire::Retries=3 -o DPkg::Lock::Timeout=60 install -y \
    wireguard-tools iproute2 iptables python3 conntrack ca-certificates

! ip link show "$interface" >/dev/null 2>&1 || fail "L’interface $interface existe déjà."
[[ -z $(ss -H -lun "sport = :$port") ]] || fail "Le port UDP demandé est déjà utilisé."
python3 - <<'PY'
import ipaddress
import json
import subprocess

for family, prefix in (("-4", "10.78.0.0/24"), ("-6", "fd78::/64")):
    intended = ipaddress.ip_network(prefix)
    routes = json.loads(subprocess.check_output(["ip", "-j", family, "route", "show", "table", "all"]))
    for route in routes:
        destination = route.get("dst", "default")
        if destination != "default" and intended.overlaps(ipaddress.ip_network(destination, strict=False)):
            raise SystemExit(f"Le réseau CloudVPN {prefix} est déjà utilisé sur ce VPS.")
default = json.loads(subprocess.check_output(["ip", "-j", "-4", "route", "show", "table", "main", "default"]))
if not any(route.get("dev") for route in default):
    raise SystemExit("Une route IPv4 de sortie est requise dans la table principale.")
PY

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
wg genkey > "$work/private"
public=$(wg pubkey < "$work/private")
printf 'header = "Authorization: Bearer %s"\n' "$token" |
    curl --config - --proto '=https' --connect-timeout 10 --max-time 60 --fail --silent --show-error \
        --header 'Content-Type: application/json' --data "{\"public_key\":\"$public\"}" \
        --output "$work/enrollment.json" "$enrollment" ||
    fail "Rattachement refusé. Si la commande a expiré ou a déjà été utilisée, génère-en une nouvelle dans CloudVPN."
unset token

python3 - "$work" "$port" <<'PY'
import json
import pathlib
import sys

work = pathlib.Path(sys.argv[1])
response = json.loads((work / "enrollment.json").read_text())
if response["port"] != int(sys.argv[2]) or response["settings"].get("attached") is not True:
    raise SystemExit("Réponse de rattachement CloudVPN invalide.")
(work / "agent.json").write_text(json.dumps(response["settings"]))
(work / "agent.py").write_text(response["agent"])
PY

install -d -m 0700 "$dir"
mkdir -p /etc/wireguard
install -m 0600 "$work/agent.json" "$work/agent.py" "$dir/"
printf '%s\n' "$port" > "$dir/port"
cat > "$config" <<CONF
[Interface]
Address = 10.78.0.1/24, fd78::1/64
ListenPort = $port
PrivateKey = $(cat "$work/private")
CONF

install_services
rm -f -- "$dir/detached"
start_services
printf '%s\n' "Installation terminée. CloudVPN attend le premier contact de l’agent. Vérifie que le port UDP $port est accessible."
