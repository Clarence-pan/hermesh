import Testing
@testable import HermeshSessions

private let envA = ProjectRef(machineId: "mac-a", machineName: "Environment A", projectId: "foo")
private let envB = ProjectRef(machineId: "mac-b", machineName: "Environment B", projectId: "foo")
private let unique = ProjectRef(machineId: "mac-a", machineName: "Environment A", projectId: "bar")
private let all = [envA, envB, unique]

@Test func projectQueryOpensForAtToken() {
    #expect(projectQuery("@") == ProjectMentionHit(start: 0, query: ""))
    #expect(projectQuery("see @fo") == ProjectMentionHit(start: 4, query: "fo"))
    #expect(projectQuery("user@host") == nil)
}

@Test func selectingEnvironmentAResolvesOnlyThatProject() {
    let mention = projectMention(envA, projects: all)
    #expect(mention == "@mac-a/foo")
    let inserted = insertProjectMention("@", start: 0, caret: 1, mention: mention)
    #expect(inserted.text == "@mac-a/foo ")
    let resolved = resolveProjectMentions(inserted.text, projects: all)
    #expect(resolved == [envA])
}

@Test func bareAmbiguousNameAttachesNothing() {
    #expect(resolveProjectMentions("please check @foo", projects: all).isEmpty)
}

@Test func uniqueProjectNameStillResolves() {
    #expect(projectMention(unique, projects: all) == "@bar")
    #expect(resolveProjectMentions("ship @bar", projects: all) == [unique])
}

@Test func sentTextShowsEnvironmentForSharedNames() {
    #expect(displayProjectMentions("look at @mac-a/foo", projects: all) == "look at @foo · Environment A")
}
