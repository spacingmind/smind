import Testing
@testable import SmindKit

struct MarkdownTests {
    @Test func readsTheBlocksAgentsWrite() {
        let source = """
        # Title
        First line
        second line

        - one
          more of one
          - nested
        2. two
        > said
        > twice
        ---
        ```swift
        let a = "- not a list"

        # not a heading
        ```
        End **bold**.
        """
        #expect(MarkdownBlock.parse(source) == [
            .heading(level: 1, text: "Title"),
            .paragraph("First line\nsecond line"),
            .listItem(marker: "•", depth: 0, text: "one\nmore of one"),
            .listItem(marker: "•", depth: 1, text: "nested"),
            .listItem(marker: "2.", depth: 0, text: "two"),
            .quote("said\ntwice"),
            .rule,
            .code(language: "swift", text: "let a = \"- not a list\"\n\n# not a heading"),
            .paragraph("End **bold**."),
        ])
    }

    @Test func anOpenFenceIsCodeAlready() {
        #expect(MarkdownBlock.parse("x\n```\na\nb") == [.paragraph("x"), .code(language: "", text: "a\nb")])
    }

    @Test func aFenceClosesOnlyOnItsOwnKind() {
        #expect(MarkdownBlock.parse("````md\n```\ninner\n```\n````") == [.code(language: "md", text: "```\ninner\n```")])
    }

    @Test(arguments: ["#hashtag", "-5 degrees", "1.5 times", "**bold** start", "```inline``` code", "2026 was fine"])
    func plainTextStaysAParagraph(text: String) {
        #expect(MarkdownBlock.parse(text) == [.paragraph(text)])
    }

    @Test func readsTablesWithTheirAlignment() {
        let source = """
        Results:
        | Name | Time | Ok |
        |:-----|-----:|:--:|
        | `a \\| b` | 1 ms |
        c | 2 ms | yes | extra
        - done
        """
        #expect(MarkdownBlock.parse(source) == [
            .paragraph("Results:"),
            .table(
                header: ["Name", "Time", "Ok"], alignments: [.leading, .trailing, .center],
                rows: [["`a | b`", "1 ms", ""], ["c", "2 ms", "yes"]]
            ),
            .listItem(marker: "•", depth: 0, text: "done"),
        ])
    }

    @Test(arguments: ["a | b", "a | b\n--- | --- | ---", "a\n---", "a | b\n-- x | --"])
    func linesWithPipesAreNotAlwaysATable(source: String) {
        #expect(!MarkdownBlock.parse(source).contains { if case .table = $0 { true } else { false } })
    }

    @Test func readsTaskLists() {
        #expect(MarkdownBlock.parse("- [x] done\n- [ ] **open**\n- [link](https://a.b)") == [
            .listItem(marker: "☑", depth: 0, text: "done"),
            .listItem(marker: "☐", depth: 0, text: "**open**"),
            .listItem(marker: "•", depth: 0, text: "[link](https://a.b)"),
        ])
    }

    @Test func emptyTextHasNoBlocks() {
        #expect(MarkdownBlock.parse("").isEmpty)
        #expect(MarkdownBlock.parse("\n\r\n \n").isEmpty)
    }
}
