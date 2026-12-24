import Foundation
import Testing
@testable import HermeshSessions

@Test func wavHeaderIs16kMonoPcm() {
    let wav = encodeWavPcm16Mono([0, 1000, -1000])
    #expect(String(decoding: wav.prefix(4), as: UTF8.self) == "RIFF")
    #expect(wav.count == 44 + 6)
    #expect(wav[22] == 1)
    #expect(wav[24] == 0x80 && wav[25] == 0x3e) // 16000 little endian
}

@Test func contextKeepsNewestTurnsAndHotwords() {
    let built = buildVoiceContext(VoiceContextInput(
        includeMeta: true,
        includeTurns: true,
        glossary: ["Kelira"],
        project: "hermesh",
        skills: ["review"],
        turns: (0..<8).map { VoiceTurn(user: "u\($0)", assistant: "a\($0)") }
    ))
    let users = built.messages.filter { $0.role == "user" }
    let assistants = built.messages.filter { $0.role == "assistant" }
    #expect(users.count <= 5)
    #expect(assistants.count <= 5)
    #expect(built.vocabulary["Kelira"] == 5)
    #expect(built.vocabulary["hermesh"] == 5)
    #expect(users.last?.text == "u7")
}

@Test func clipTurnCapsAt400() {
    let clipped = clipTurn(user: String(repeating: "u", count: 300), assistant: String(repeating: "a", count: 300))
    #expect(clipped.user.count + clipped.assistant.count == 400)
}

@Test func bailianParsesTextAndErrors() throws {
    #expect(try parseBailianResponse(["output": ["text": " hello "]]) == "hello")
    #expect(try parseBailianResponse(["output": ["sentence": ["text": "world"]]]) == "world")
    #expect(parseBailianError(status: 401, body: ["code": "InvalidApiKey", "message": "bad"]) == "InvalidApiKey: bad")
    #expect(bailianEndpoint(region: "cn-beijing", workspaceId: "ws1", customEndpoint: "") == "https://ws1.cn-beijing.maas.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation")
}
