import SulkyKit
import Testing

/// ssh's askpass prompts, in OpenSSH 9's own words.
struct AskpassPromptTests {
    static let unknownKey =
        "The authenticity of host 'devbox (100.64.0.7)' can't be established.\n"
        + "ED25519 key fingerprint is SHA256:Fp1x0cWl2u8m2vJxKq9b5wQ8m1t3o0b7cXz3hN6yQ0E.\n"
        + "This key is not known by any other names.\n"
        + "Are you sure you want to continue connecting (yes/no/[fingerprint])? "
    static let knownByOtherNames =
        "The authenticity of host 'devbox (100.64.0.7)' can't be established.\n"
        + "ED25519 key fingerprint is SHA256:Fp1x0cWl2u8m2vJxKq9b5wQ8m1t3o0b7cXz3hN6yQ0E.\n"
        + "This host key is known by the following other names/addresses:\n"
        + "    ~/.ssh/known_hosts:12: 100.64.0.7\n"
        + "Are you sure you want to continue connecting (yes/no/[fingerprint])? "
    static let otherTypeKnown =
        "The authenticity of host 'devbox (100.64.0.7)' can't be established, but keys of different type are already known for this host.\n"
        + "ECDSA key fingerprint is SHA256:Q3n0aZ2b9mF0vY7c1x8kq2RrT5o4uW6eH1jL0pN9sDg.\n"
        + "Are you sure you want to continue connecting (yes/no/[fingerprint])? "

    @Test(arguments: [
        (unknownKey, "ED25519", "SHA256:Fp1x0cWl2u8m2vJxKq9b5wQ8m1t3o0b7cXz3hN6yQ0E", false),
        (knownByOtherNames, "ED25519", "SHA256:Fp1x0cWl2u8m2vJxKq9b5wQ8m1t3o0b7cXz3hN6yQ0E", false),
        (otherTypeKnown, "ECDSA", "SHA256:Q3n0aZ2b9mF0vY7c1x8kq2RrT5o4uW6eH1jL0pN9sDg", true),
    ])
    func newHostKey(text: String, keyType: String, fingerprint: String, otherTypesKnown: Bool) {
        let prompt = AskpassPrompt.classify(prompt: text, hint: nil)
        #expect(prompt == .newHostKey(host: "devbox (100.64.0.7)", keyType: keyType, fingerprint: fingerprint,
                                      otherTypesKnown: otherTypesKnown, text: text))
        #expect(prompt.mayAnswerYes)
        #expect(prompt.text == text)
    }

    @Test(arguments: [
        ("Are you sure you want to continue connecting (yes/no)? ", nil,
         AskpassPrompt.otherConfirm(text: "Are you sure you want to continue connecting (yes/no)? ")),
        ("Enter passphrase for key '/Users/berk/.ssh/id_ed25519': ", nil,
         .passphrase(text: "Enter passphrase for key '/Users/berk/.ssh/id_ed25519': ")),
        ("Enter PIN for ED25519-SK key /Users/berk/.ssh/id_ed25519_sk: ", nil,
         .pin(text: "Enter PIN for ED25519-SK key /Users/berk/.ssh/id_ed25519_sk: ")),
        ("Confirm user presence for key ED25519-SK SHA256:abc", "none",
         .presence(text: "Confirm user presence for key ED25519-SK SHA256:abc")),
        ("berk@jump.example.org's password: ", nil, .password(text: "berk@jump.example.org's password: ")),
        ("Password: ", "confirm", .password(text: "Password: ")),
        ("Allow use of key id_ed25519?", "confirm", .unknown(text: "Allow use of key id_ed25519?")),
    ] as [(String, String?, AskpassPrompt)])
    func others(text: String, hint: String?, want: AskpassPrompt) {
        let prompt = AskpassPrompt.classify(prompt: text, hint: hint)
        #expect(prompt == want)
        #expect(!prompt.mayAnswerYes)
    }

    static let ed25519Line = "ED25519 key fingerprint is SHA256:Fp1x0cWl2u8m2vJxKq9b5wQ8m1t3o0b7cXz3hN6yQ0E.\n"
    static let notEstablished = "The authenticity of host 'devbox (100.64.0.7)' can't be established.\n"
    static let askFingerprint = "Are you sure you want to continue connecting (yes/no/[fingerprint])? "
    static let noFingerprint: String = notEstablished + askFingerprint
    static let notMarkedUnknown: String = "Host 'devbox (100.64.0.7)'\n" + ed25519Line + askFingerprint
    static let md5Fingerprint: String = notEstablished + "ED25519 key fingerprint is MD5:aa:bb.\n" + askFingerprint
    static let onlyYesNo: String = notEstablished + ed25519Line + "Are you sure you want to continue connecting (yes/no)? "

    /// A host key question with a marker missing is never one the app may
    /// answer yes.
    @Test(arguments: [noFingerprint, notMarkedUnknown, md5Fingerprint, onlyYesNo])
    func incompleteHostKey(text: String) {
        let prompt = AskpassPrompt.classify(prompt: text, hint: nil)
        #expect(!prompt.mayAnswerYes)
        if case .newHostKey = prompt { Issue.record("classified as a new host key") }
    }

    /// A host key text under the hint "none" is a notice, not a question.
    @Test func hintNoneWins() {
        #expect(AskpassPrompt.classify(prompt: Self.unknownKey, hint: "none") == .presence(text: Self.unknownKey))
    }
}
