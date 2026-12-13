import Foundation
import SystemExtensions

private enum ActivationError: LocalizedError {
    case restart, approval, timeout, downgrade

    var errorDescription: String? {
        switch self {
        case .restart: "Redémarre le Mac pour terminer la modification de l’extension CloudVPN."
        case .approval: "Autorise l’extension CloudVPN dans Réglages Système, puis réessaie."
        case .timeout: "macOS n’a pas confirmé la modification de l’extension CloudVPN."
        case .downgrade: "Une version plus récente ou identique de l’extension CloudVPN est déjà installée."
        }
    }
}

// OSSystemExtensionRequest holds its delegate weakly. Keep it alive until the
// request completes, including while macOS waits for the user's approval.
final class SystemExtension: NSObject, OSSystemExtensionRequestDelegate {
    private var completion: CheckedContinuation<Void, Error>?
    private var needsApproval = false
    private var rejectedVersion = false

    @MainActor
    static func change(_ identifier: String, activate: Bool) async throws {
        let delegate = SystemExtension()
        let request = activate
            ? OSSystemExtensionRequest.activationRequest(forExtensionWithIdentifier: identifier, queue: .main)
            : OSSystemExtensionRequest.deactivationRequest(forExtensionWithIdentifier: identifier, queue: .main)
        request.delegate = delegate
        defer { withExtendedLifetime((request, delegate)) {} }
        try await withCheckedThrowingContinuation { continuation in
            delegate.completion = continuation
            DispatchQueue.main.asyncAfter(deadline: .now() + 120) { [weak delegate] in
                guard let delegate else { return }
                delegate.finish(delegate.needsApproval ? ActivationError.approval : ActivationError.timeout)
            }
            OSSystemExtensionManager.shared.submitRequest(request)
        }
    }

    private func finish(_ error: Error?) {
        guard let continuation = completion else { return }
        completion = nil
        if let error { continuation.resume(throwing: error) }
        else { continuation.resume() }
    }

    func requestNeedsUserApproval(_ request: OSSystemExtensionRequest) {
        needsApproval = true
        FileHandle.standardError.write(Data("Autorise CloudVPN dans Réglages Système.\n".utf8))
    }

    func request(_ request: OSSystemExtensionRequest, actionForReplacingExtension existing: OSSystemExtensionProperties,
                 withExtension candidate: OSSystemExtensionProperties) -> OSSystemExtensionRequest.ReplacementAction {
        let version = candidate.bundleShortVersion.compare(existing.bundleShortVersion, options: .numeric)
        let build = candidate.bundleVersion.compare(existing.bundleVersion, options: .numeric)
        if version == .orderedDescending || (version == .orderedSame && build == .orderedDescending) {
            return .replace
        }
        rejectedVersion = true
        return .cancel
    }

    func request(_ request: OSSystemExtensionRequest, didFinishWithResult result: OSSystemExtensionRequest.Result) {
        finish(result == .completed ? nil : ActivationError.restart)
    }

    func request(_ request: OSSystemExtensionRequest, didFailWithError error: Error) {
        finish(rejectedVersion ? ActivationError.downgrade : error)
    }
}
