import Foundation
import WireGuardKit

enum ProfileError: LocalizedError {
    case invalid, adapter

    var errorDescription: String? {
        switch self {
        case .invalid: "Configuration WireGuard invalide."
        case .adapter: "Le moteur WireGuard n’a pas pu démarrer."
        }
    }
}

func parseCloudVPNProfile(_ text: String) throws -> TunnelConfiguration {
    var sections = [String: [String: String]]()
    var current = ""
    for line in text.split(whereSeparator: \.isNewline) {
        let entry = line.trimmingCharacters(in: .whitespaces)
        if entry == "[Interface]" || entry == "[Peer]" {
            guard sections[entry] == nil else { throw ProfileError.invalid }
            current = entry
            sections[current] = [:]
            continue
        }
        let fields = entry.split(separator: "=", maxSplits: 1)
        guard fields.count == 2, sections[current] != nil else { throw ProfileError.invalid }
        let key = fields[0].trimmingCharacters(in: .whitespaces)
        let value = fields[1].trimmingCharacters(in: .whitespaces)
        guard sections[current]?[key] == nil else { throw ProfileError.invalid }
        sections[current]?[key] = value
    }

    guard let local = sections["[Interface]"], let remote = sections["[Peer]"],
          let privateValue = local["PrivateKey"], let privateKey = PrivateKey(base64Key: privateValue),
          let publicValue = remote["PublicKey"], let publicKey = PublicKey(base64Key: publicValue),
          let endpointValue = remote["Endpoint"], let endpoint = Endpoint(from: endpointValue),
          let keepaliveValue = remote["PersistentKeepalive"], let keepalive = UInt16(keepaliveValue) else {
        throw ProfileError.invalid
    }

    var interface = InterfaceConfiguration(privateKey: privateKey)
    interface.addresses = try values(local["Address"], IPAddressRange.init(from:))
    interface.dns = try values(local["DNS"], DNSServer.init(from:))

    var peer = PeerConfiguration(publicKey: publicKey)
    peer.endpoint = endpoint
    peer.allowedIPs = try values(remote["AllowedIPs"], IPAddressRange.init(from:))
    peer.persistentKeepAlive = keepalive
    return TunnelConfiguration(name: "CloudVPN", interface: interface, peers: [peer])
}

private func values<T>(_ value: String?, _ parse: (String) -> T?) throws -> [T] {
    guard let value, !value.isEmpty else { throw ProfileError.invalid }
    return try value.split(separator: ",", omittingEmptySubsequences: false).map { part in
        guard let item = parse(part.trimmingCharacters(in: .whitespaces)) else { throw ProfileError.invalid }
        return item
    }
}
