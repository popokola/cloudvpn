import Foundation
import NetworkExtension

private struct StartRequest: Decodable {
    let name: String
    let configuration: String
    let expires: Double
}

private struct Result: Encodable {
    var status: String? = nil
    var name: String? = nil
    var error: String? = nil
}

private enum TunnelError: LocalizedError {
    case command, profile, session, busy, start, timeout

    var errorDescription: String? {
        switch self {
        case .command: "Commande VPN invalide."
        case .profile: "Profil CloudVPN invalide."
        case .session: "La session Network Extension est indisponible."
        case .busy: "Déconnecte le tunnel CloudVPN avant cette opération."
        case .start: "macOS n’a pas pu établir le tunnel. Vérifie l’autorisation VPN et la signature."
        case .timeout: "macOS n’a pas confirmé le changement d’état du tunnel à temps."
        }
    }
}

@main
struct CloudVPNTunnel {
    private static let providerID = "dev.c6x.cloudvpn.tunnelhost.packet-tunnel"

    @MainActor
    static func main() async {
        do {
            try send(await perform(CommandLine.arguments.dropFirst().first))
        } catch {
            try? send(Result(error: error.localizedDescription))
        }
    }

    private static func send(_ result: Result) throws {
        FileHandle.standardOutput.write(try JSONEncoder().encode(result))
    }

    @MainActor
    private static func perform(_ command: String?) async throws -> Result {
        let installed = try await NETunnelProviderManager.loadAllFromPreferences().first {
            ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerID
        }
        switch command {
        case "status":
            return result(for: installed)
        case "activate", "deactivate":
            if let manager = installed, manager.connection.status != .disconnected && manager.connection.status != .invalid {
                throw TunnelError.busy
            }
            let activate = command == "activate"
            try await SystemExtension.change(providerID, activate: activate)
            return Result(status: activate ? "activated" : "deactivated")
        case "connect":
            let data = try FileHandle.standardInput.readToEnd() ?? Data()
            let request = try JSONDecoder().decode(StartRequest.self, from: data)
            guard request.name.range(of: "^cvpn-[a-z0-9-]{1,58}$", options: .regularExpression) != nil,
                  Date(timeIntervalSince1970: request.expires) > Date(),
                  !request.configuration.isEmpty, request.configuration.utf8.count <= 8192 else {
                throw TunnelError.profile
            }
            let manager = installed ?? NETunnelProviderManager()
            guard manager.connection.status == .disconnected || manager.connection.status == .invalid else {
                throw TunnelError.busy
            }
            try await SystemExtension.change(providerID, activate: true)
            guard Date(timeIntervalSince1970: request.expires) > Date() else { throw TunnelError.profile }
            let profile = NETunnelProviderProtocol()
            profile.providerBundleIdentifier = providerID
            profile.serverAddress = "CloudVPN"
            profile.providerConfiguration = ["name": request.name]
            manager.protocolConfiguration = profile
            manager.localizedDescription = "CloudVPN"
            manager.isEnabled = true
            manager.isOnDemandEnabled = false
            try await manager.saveToPreferences()
            try await manager.loadFromPreferences()
            guard let session = manager.connection as? NETunnelProviderSession else { throw TunnelError.session }
            try session.startTunnel(options: [
                "configuration": request.configuration as NSString,
                "expires": NSNumber(value: request.expires)
            ])
            do {
                try await waitForConnection(manager, starting: true)
            } catch {
                manager.connection.stopVPNTunnel()
                throw error
            }
            return result(for: manager)
        case "disconnect":
            if let manager = installed, manager.connection.status != .disconnected && manager.connection.status != .invalid {
                manager.connection.stopVPNTunnel()
                try await waitForConnection(manager, starting: false)
            }
            return result(for: installed)
        default:
            throw TunnelError.command
        }
    }

    @MainActor
    private static func waitForConnection(_ manager: NETunnelProviderManager, starting: Bool) async throws {
        for attempt in 0..<120 {
            let status = manager.connection.status
            if starting {
                if status == .connected { return }
                if attempt >= 8 && (status == .disconnected || status == .invalid) {
                    throw TunnelError.start
                }
            } else if status == .disconnected || status == .invalid {
                return
            }
            try await Task.sleep(for: .milliseconds(250))
        }
        throw TunnelError.timeout
    }

    private static func result(for manager: NETunnelProviderManager?) -> Result {
        let status: String
        switch manager?.connection.status {
        case .connected: status = "connected"
        case .connecting: status = "connecting"
        case .disconnecting: status = "disconnecting"
        case .reasserting: status = "reasserting"
        default: status = "disconnected"
        }
        let name = (manager?.protocolConfiguration as? NETunnelProviderProtocol)?
            .providerConfiguration?["name"] as? String
        return Result(status: status, name: name)
    }
}
