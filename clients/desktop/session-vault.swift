import CryptoKit
import Foundation
import LocalAuthentication

private struct SealedSession: Codable {
    let deviceKey: Data
    let senderKey: Data
    let ciphertext: Data
}

private enum VaultError: Error {
    case unavailable, invalidOperation, missingCiphertext
}

private func encryptionKey(from secret: SharedSecret) -> SymmetricKey {
    secret.hkdfDerivedSymmetricKey(
        using: SHA256.self,
        salt: Data(),
        sharedInfo: Data("CloudVPN desktop session v1".utf8),
        outputByteCount: 32
    )
}

private func runVault() throws {
    guard SecureEnclave.isAvailable else { throw VaultError.unavailable }

    let context = LAContext()
    context.interactionNotAllowed = true
    let input = FileHandle.standardInput.readDataToEndOfFile()
    let output: Data

    switch CommandLine.arguments.dropFirst().first {
    case "seal":
        let device = try SecureEnclave.P256.KeyAgreement.PrivateKey(authenticationContext: context)
        let sender = P256.KeyAgreement.PrivateKey()
        let secret = try sender.sharedSecretFromKeyAgreement(with: device.publicKey)
        let box = try AES.GCM.seal(input, using: encryptionKey(from: secret))
        guard let ciphertext = box.combined else { throw VaultError.missingCiphertext }
        output = try JSONEncoder().encode(SealedSession(
            deviceKey: device.dataRepresentation,
            senderKey: sender.publicKey.x963Representation,
            ciphertext: ciphertext
        ))
    case "open":
        let session = try JSONDecoder().decode(SealedSession.self, from: input)
        let device = try SecureEnclave.P256.KeyAgreement.PrivateKey(
            dataRepresentation: session.deviceKey,
            authenticationContext: context
        )
        let sender = try P256.KeyAgreement.PublicKey(x963Representation: session.senderKey)
        let secret = try device.sharedSecretFromKeyAgreement(with: sender)
        let box = try AES.GCM.SealedBox(combined: session.ciphertext)
        output = try AES.GCM.open(box, using: encryptionKey(from: secret))
    default:
        throw VaultError.invalidOperation
    }

    FileHandle.standardOutput.write(output)
}

do {
    try runVault()
} catch {
    exit(EXIT_FAILURE)
}
