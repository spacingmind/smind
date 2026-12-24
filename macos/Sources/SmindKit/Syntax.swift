import Foundation

/// Colors for code: small rules that serve many languages, rather than a parser for each.
public struct Syntax: Sendable {
    public enum Kind: Sendable { case comment, string, number, keyword, type, function, property }

    public struct Token: Equatable, Sendable {
        /// In UTF-16 units, as text views count.
        public var range: NSRange
        public var kind: Kind
    }

    var keywords: Set<String> = []
    var line: [String] = []
    var block: (String, String)?
    var quotes = "\"'"
    /// Quotes that may span lines.
    var longQuotes: [String] = []
    var capitalsAreTypes = false
    var ignoresCase = false
    /// "key: value" files, where the key stands first on its line.
    var hasKeys = false
    var isMarkup = false
    var hasCalls = true

    /// Nil for a language without rules: its text stays plain.
    public init?(language: String) {
        switch language.lowercased() {
        case "swift": self.init(c: "actor any as associatedtype async await break case catch class continue default defer deinit do else enum extension false fallthrough fileprivate final for func guard if import in indirect init inout internal is lazy let mutating nil nonisolated open operator override private protocol public repeat required rethrows return self Self some static struct subscript super switch throw throws true try typealias unowned var weak where while", long: ["\"\"\""], quotes: "\"")
        case "go", "golang": self.init(c: "break case chan const continue default defer else fallthrough false for func go goto if import interface iota map nil package range return select struct switch true type var any bool byte error float64 int int32 int64 rune string uint8", long: ["`"])
        case "js", "jsx", "ts", "tsx", "javascript", "typescript", "mjs", "cjs", "mts": self.init(c: "abstract any as async await boolean break case catch class const constructor continue declare default delete do else enum export extends false finally for from function get if implements import in instanceof interface keyof let namespace never new null number of private protected public readonly return satisfies set static string super switch this throw true try type typeof undefined unknown var void while yield", long: ["`"])
        case "rs", "rust": self.init(c: "as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while i32 i64 u8 u32 u64 usize str bool", quotes: "\"")
        case "c", "h", "cpp", "cc", "hpp", "cxx", "objc", "m", "mm", "c++": self.init(c: "auto bool break case catch char class const constexpr continue default delete do double else enum explicit extern false float for friend goto if inline int long namespace new nullptr operator private protected public return short signed sizeof static struct switch template this throw true try typedef typename union unsigned using virtual void volatile while")
        case "java", "kt", "kotlin", "cs", "csharp", "scala", "dart", "groovy", "gradle": self.init(c: "abstract as async await boolean break case catch char class companion const continue data default do double else enum extends false final finally float for foreach fun get if implements import in int interface internal is lateinit long namespace new null object open out override package private protected public readonly return sealed set short static string struct super suspend switch this throw throws true try typealias using val var virtual void when where while", long: ["\"\"\""])
        case "php": self.init(c: "abstract and array as break case catch class const continue declare default do echo else elseif enum extends false final finally fn for foreach function global if implements include instanceof interface match namespace new null or private protected public readonly require return static switch throw trait true try use var while yield")
            line.append("#")
        case "py", "python", "pyi":
            self.init(hash: "and as assert async await break case class continue def del elif else except False finally for from global if import in is lambda match None nonlocal not or pass raise return self True try while with yield", long: ["\"\"\"", "'''"])
            capitalsAreTypes = true
        case "rb", "ruby": self.init(hash: "alias and begin break case class def do else elsif end ensure false for if in module next nil not or raise redo require rescue retry return self super then true unless until when while yield")
            capitalsAreTypes = true
        case "sh", "bash", "zsh", "shell", "console", "fish": self.init(hash: "case do done elif else esac exit export fi for function if in local readonly return set shift then trap unset until while", long: ["\"", "'"])
            hasCalls = false
        case "make", "makefile", "mk", "dockerfile", "docker", "r", "perl", "pl", "elixir", "ex", "exs", "tf", "hcl", "nix": self.init(hash: "ADD ARG CMD COPY ENTRYPOINT ENV EXPOSE FROM RUN USER VOLUME WORKDIR def do else end false for function if ifdef ifeq ifneq endif in include let my null resource return sub then true use variable")
        case "yaml", "yml", "toml", "ini", "conf", "cfg", "properties", "env":
            self.init(hash: "true false null yes no on off")
            hasKeys = true
            hasCalls = false
        case "json", "jsonc", "json5":
            self.init(c: "true false null", quotes: "\"")
            (hasKeys, hasCalls, capitalsAreTypes) = (true, false, false)
        case "sql":
            self.init(c: "add all alter and as asc begin between by cascade case check column commit constraint create cross default delete desc distinct drop else end exists foreign from full group having if in index inner insert into is join key left like limit not null offset on or order outer primary references returning right select set table then transaction trigger union unique update using values view when where with bigint integer text varchar boolean timestamp serial")
            line = ["--"]
            (ignoresCase, capitalsAreTypes) = (true, false)
        case "lua", "hs", "haskell", "elm": self.init(c: "and break case class data deriving do else elseif end false for function goto if import in instance let local module newtype nil not of or repeat return then true type until where while")
            line = ["--"]
        case "css", "scss", "less", "sass":
            self.init(c: "important import media supports from to")
            (hasKeys, capitalsAreTypes) = (true, false)
        case "html", "xml", "svg", "vue", "svelte", "plist", "xhtml", "storyboard":
            self.init(keywords: "", line: [])
            block = ("<!--", "-->")
            (isMarkup, hasCalls) = (true, false)
        case "zig", "proto", "graphql", "gql", "sol": self.init(c: "const enum fn message fragment import input interface mutation package pub query return rpc scalar schema service struct subscription syntax try type union var")
        default: return nil
        }
    }

    private init(keywords: String, line: [String]) {
        self.keywords = Set(keywords.split(separator: " ").map(String.init))
        self.line = line
    }

    private init(c keywords: String, long: [String] = [], quotes: String = "\"'") {
        self.init(keywords: keywords, line: ["//"])
        block = ("/*", "*/")
        longQuotes = long
        self.quotes = quotes
        capitalsAreTypes = true
    }

    private init(hash keywords: String, long: [String] = []) {
        self.init(keywords: keywords, line: ["#"])
        longQuotes = long
    }

    /// The language of a file, by its name.
    public static func language(path: String) -> String {
        let name = (path as NSString).lastPathComponent.lowercased()
        switch name {
        case "makefile", "dockerfile": return name
        case "gemfile", "rakefile", "podfile": return "ruby"
        case "go.mod", "go.sum": return "go"
        case ".gitignore", ".dockerignore", ".gitattributes", "codeowners": return "conf"
        default:
            if name.hasPrefix(".env") { return "env" }
            return (name as NSString).pathExtension
        }
    }

    public func tokens(in text: String) -> [Token] {
        let code = Array(text.utf16)
        var tokens: [Token] = []
        var i = 0
        var startsLine = true
        let long = longQuotes.map { Array($0.utf16) }.sorted { $0.count > $1.count }
        let line = line.map { Array($0.utf16) }
        let block = block.map { (Array($0.0.utf16), Array($0.1.utf16)) }
        let quotes = Set(quotes.utf16)
        let newline: UInt16 = 10, backslash: UInt16 = 92

        func starts(_ mark: [UInt16], at index: Int) -> Bool {
            index + mark.count <= code.count && code[index..<index + mark.count].elementsEqual(mark)
        }
        func end(of mark: [UInt16], from index: Int, escapes: Bool) -> Int {
            var j = index
            while j < code.count {
                if escapes, code[j] == backslash { j += 2; continue }
                if starts(mark, at: j) { return j + mark.count }
                j += 1
            }
            return code.count
        }
        func add(_ kind: Kind, _ from: Int, _ to: Int) {
            tokens.append(Token(range: NSRange(location: from, length: min(to, code.count) - from), kind: kind))
        }
        func next(after index: Int) -> UInt16? {
            var j = index
            while j < code.count, code[j] == 32 { j += 1 }
            return j < code.count ? code[j] : nil
        }

        while i < code.count {
            let c = code[i]
            if c == newline || c == 32 || c == 9 {
                if c == newline { startsLine = true }
                i += 1
                continue
            }
            defer { startsLine = false }
            if let block, starts(block.0, at: i) {
                let stop = end(of: block.1, from: i + block.0.count, escapes: false)
                add(.comment, i, stop)
                i = stop
            } else if let mark = line.first(where: { starts($0, at: i) }), mark != [35] || i == 0 || code[i - 1] == newline || code[i - 1] == 32 || code[i - 1] == 9 {
                // A "#" inside a word, as in "$#" or a URL, starts no comment.
                let stop = code[i...].firstIndex(of: newline) ?? code.count
                add(.comment, i, stop)
                i = stop
            } else if let mark = long.first(where: { starts($0, at: i) }) {
                let stop = end(of: mark, from: i + mark.count, escapes: true)
                add(.string, i, stop)
                i = stop
            } else if quotes.contains(c) {
                var j = i + 1
                while j < code.count, code[j] != c, code[j] != newline { j += code[j] == backslash ? 2 : 1 }
                let stop = min(j < code.count && code[j] == c ? j + 1 : j, code.count)
                add(hasKeys && next(after: stop) == 58 ? .property : .string, i, stop)
                i = stop
            } else if isMarkup, c == 60 {
                var j = i + 1
                if j < code.count, code[j] == 47 || code[j] == 33 || code[j] == 63 { j += 1 }
                while j < code.count, Self.isWord(code[j]) || code[j] == 45 || code[j] == 58 { j += 1 }
                add(.keyword, i, j)
                i = j
            } else if (48...57).contains(c) {
                var j = i
                while j < code.count, Self.isWord(code[j]) || code[j] == 46 && j + 1 < code.count && (48...57).contains(code[j + 1]) { j += 1 }
                add(.number, i, j)
                i = j
            } else if Self.isWord(c) {
                var j = i
                while j < code.count, Self.isWord(code[j]) || hasKeys && (code[j] == 45 || code[j] == 46) { j += 1 }
                let word = String(decoding: code[i..<j], as: UTF16.self)
                if hasKeys, startsLine || i >= 2 && code[i - 1] == 32 && code[i - 2] == 45, let after = next(after: j), after == 58 || after == 61 {
                    add(.property, i, j)
                } else if keywords.contains(ignoresCase ? word.lowercased() : word) {
                    add(.keyword, i, j)
                } else if hasCalls, j < code.count, code[j] == 40 {
                    add(.function, i, j)
                } else if capitalsAreTypes, (65...90).contains(c), j - i > 1 {
                    add(.type, i, j)
                } else if isMarkup, next(after: j) == 61 {
                    add(.property, i, j)
                }
                i = j
            } else {
                i += 1
            }
        }
        return tokens
    }

    private static func isWord(_ c: UInt16) -> Bool {
        (48...57).contains(c) || (65...90).contains(c) || (97...122).contains(c) || c == 95 || c == 36 || c > 127
    }
}
