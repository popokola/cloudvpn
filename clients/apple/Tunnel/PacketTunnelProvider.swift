import Foundation
import NetworkExtension
import WireGuardKit

final class PacketTunnelProvider: NEPacketTunnelProvider {
    private lazy var adapter = WireGuardAdapter(with: self) { _, _ in }
    private var expiration: DispatchWorkItem?

    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        DispatchQueue.main.async { [self] in
            do {
                guard let profile = options?["configuration"] as? String,
                      let expiry = options?["expires"] as? NSNumber else { throw ProfileError.invalid }
                let remaining = Date(timeIntervalSince1970: expiry.doubleValue).timeIntervalSinceNow
                guard remaining > 0 else { throw ProfileError.invalid }
                let configuration = try parseCloudVPNProfile(profile)
                let deadline = DispatchWorkItem { [weak self] in self?.cancelTunnelWithError(nil) }
                self.expiration = deadline
                DispatchQueue.main.asyncAfter(wallDeadline: .now() + remaining, execute: deadline)
                self.adapter.start(tunnelConfiguration: configuration) { error in
                    if error != nil { deadline.cancel() }
                    completionHandler(error == nil ? nil : ProfileError.adapter)
                }
            } catch {
                completionHandler(error)
            }
        }
    }

    override func stopTunnel(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
        DispatchQueue.main.async {
            self.expiration?.cancel()
            self.expiration = nil
            self.adapter.stop { _ in completionHandler() }
        }
    }
}
