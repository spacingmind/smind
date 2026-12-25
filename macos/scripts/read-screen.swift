// Prints the text in a picture, one line of text per line. smoke.sh uses it to check what the app really drew.
import Foundation
import Vision

guard CommandLine.arguments.count == 2 else {
	FileHandle.standardError.write(Data("usage: read-screen <picture>\n".utf8))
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
