// Prints the text in a picture, one line of text per line. smoke.sh uses it to check what the app really drew.
// With `--window-id <pid>`, prints the CGWindowID of the largest on-screen window owned by that process.
import CoreGraphics
import Foundation
import Vision

if CommandLine.arguments.count == 3, CommandLine.arguments[1] == "--window-id", let pid = Int32(CommandLine.arguments[2]) {
	let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
	let matching = list.compactMap { info -> (id: Int, layer: Int, area: Double)? in
		guard let owner = (info[kCGWindowOwnerPID as String] as? NSNumber)?.int32Value, owner == pid,
			  let id = (info[kCGWindowNumber as String] as? NSNumber)?.intValue
		else { return nil }
		let layer = (info[kCGWindowLayer as String] as? NSNumber)?.intValue ?? 0
		let bounds = info[kCGWindowBounds as String] as? [String: Any]
		let w = (bounds?["Width"] as? NSNumber)?.doubleValue ?? 0
		let h = (bounds?["Height"] as? NSNumber)?.doubleValue ?? 0
		return (id, layer, w * h)
	}
	let normal = matching.filter { $0.layer == 0 && $0.area > 0 }
	if let best = (normal.isEmpty ? matching : normal).max(by: { $0.area < $1.area }) {
		print(best.id)
		exit(0)
	}
	exit(1)
}

guard CommandLine.arguments.count == 2 else {
	FileHandle.standardError.write(Data("usage: read-screen <picture> | --window-id <pid>\n".utf8))
	exit(2)
}
let request = VNRecognizeTextRequest()
request.recognitionLevel = .accurate
request.usesLanguageCorrection = false
do {
	try VNImageRequestHandler(url: URL(fileURLWithPath: CommandLine.arguments[1])).perform([request])
} catch {
	FileHandle.standardError.write(Data("cannot read the picture: \(error)\n".utf8))
	exit(1)
}
for line in request.results ?? [] {
	if let text = line.topCandidates(1).first?.string { print(text) }
}
