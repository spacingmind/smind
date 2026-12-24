/// Two short texts line by line, in the form of a diff: "+" what is new, "-" what went, " " what stayed.
public enum TextDiff {
    private static func lines(of text: String) -> [String] {
        var lines = text.textLines.map { String($0) }
        if lines.last == "" { lines.removeLast() }
        return lines
    }

    public static func lines(from old: String, to new: String) -> String {
        let old = lines(of: old), new = lines(of: new), change = new.difference(from: old)
        var gone = Set<Int>(), added = Set<Int>()
        for one in change {
            switch one {
            case .remove(let at, _, _): gone.insert(at)
            case .insert(let at, _, _): added.insert(at)
            }
        }
        var result: [String] = [], (i, j) = (0, 0)
        while i < old.count || j < new.count {
            if i < old.count, gone.contains(i) { result.append("-" + old[i]); i += 1 }
            else if j < new.count, added.contains(j) { result.append("+" + new[j]); j += 1 }
            else { result.append(" " + (j < new.count ? new[j] : old[i])); i += 1; j += 1 }
        }
        return result.joined(separator: "\n")
    }
}
