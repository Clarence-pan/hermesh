import Foundation
import Testing
@testable import HermeshSessions

@Test func normalizeSlugStripsDollarAndSpace() {
    #expect(normalizeSlug("  $build  ") == "build")
    #expect(normalizeSlug("$$构建") == "构建")
}

@Test func validSlugAllowsCJKAndRejectsSpaces() {
    #expect(validSlug("build"))
    #expect(validSlug("构建"))
    #expect(validSlug("code-review_2"))
    #expect(!validSlug(""))
    #expect(!validSlug("has space"))
}

@Test func snippetQueryOpensForDollarToken() {
    #expect(snippetQuery("$") == SnippetHit(start: 0, query: ""))
    #expect(snippetQuery("$bui") == SnippetHit(start: 0, query: "bui"))
    #expect(snippetQuery("please $构建") == SnippetHit(start: 7, query: "构建"))
    #expect(snippetQuery("a$b") == nil)
    #expect(snippetQuery("$build now") == nil)
}

@Test func expandSnippetKeepsNewlines() {
    let got = expandSnippet("please $bui", start: 7, caret: 11, content: "Run tests\nthen ship")
    #expect(got.text == "please Run tests\nthen ship")
    #expect(got.caret == 26)
}

@Test func snippetStorePersistsMultiline() {
    let suite = "snippets.\(UUID().uuidString)"
    let defaults = UserDefaults(suiteName: suite)!
    defaults.removePersistentDomain(forName: suite)
    let store = SnippetStore(defaults: defaults)
    store.save([Snippet(slug: "$build", content: "one\ntwo")])
    #expect(SnippetStore(defaults: defaults).list() == [Snippet(slug: "build", content: "one\ntwo")])
}
