import Testing
@testable import HermeshSessions

@Test func skillMentionUsesEachAgentsOwnSyntax() {
    #expect(skillMention(agent: "her", name: "weekly") == "/skill:weekly")
    #expect(skillMention(agent: "pi", name: "review") == "/skill:review")
    #expect(skillMention(agent: "codex", name: "lint") == "$lint")
    #expect(skillMention(agent: "claude", name: "notes") == "/notes")
    #expect(skillMention(agent: "omp", name: "ship") == "/skill:ship")
}

@Test func slashQueryOpensOnlyForALeadingSlash() {
    #expect(slashQuery("/") == "")
    #expect(slashQuery("/rev") == "rev")
    #expect(slashQuery("/review now") == nil)
    #expect(slashQuery("see /review") == nil)
}

@Test func insertMentionReplacesASlashQuery() {
    #expect(insertMention("/rev", "/review") == "/review ")
    #expect(insertMention("please", "/skill:weekly") == "please /skill:weekly ")
}

@Test func filterSkillsMatchesNameOrDescription() {
    let skills = [
        SkillHint(name: "review", description: "Check the diff"),
        SkillHint(name: "deploy", description: "Ship to staging"),
    ]
    #expect(filterSkills(skills, query: "stag").map(\.name) == ["deploy"])
    #expect(filterSkills(skills, query: "rev").map(\.name) == ["review"])
}
