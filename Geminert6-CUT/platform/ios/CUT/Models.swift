import Foundation
import CoreMedia

struct CutFailure: LocalizedError {
    let message: String
    init(_ message: String) { self.message = message }
    var errorDescription: String? { message }
}
func require(_ condition: @autoclosure () -> Bool, _ message: String) throws {
    guard condition() else { throw CutFailure(message) }
}
func result<T>(_ reply: Any, as type: T.Type = T.self) throws -> T {
    guard let dictionary=reply as? [String:Any] else{throw CutFailure("Private engine returned an invalid response.")}
    if let error = dictionary["error"] as? String { throw CutFailure(error) }
    guard let value = dictionary["value"] as? T else { throw CutFailure("Private engine returned an invalid response.") }
    return value
}
func ok(_ reply: Any) throws {
    let success: Bool = try result(reply)
    try require(success, "Private core refused the operation.")
}
func jsonResult<T: Decodable>(_ reply: Any, as type: T.Type = T.self) throws -> T {
    let raw: String = try result(reply)
    guard let data = raw.data(using: .utf8), data.count <= 16 * 1024 * 1024 else { throw CutFailure("Portable response exceeds bounds.") }
    return try JSONDecoder().decode(type, from:data)
}
func jsonString<T: Encodable>(_ value:T) throws -> String {
    let data = try JSONEncoder().encode(value)
    guard let raw = String(data:data, encoding:.utf8) else { throw CutFailure("Unable to encode native proof.") }
    return raw
}
struct Tick: Codable, Equatable {
    let numerator: Int64
    let denominator: Int64
    var seconds: Double { denominator > 0 ? Double(numerator)/Double(denominator) : 0 }
    var cmTime: CMTime { denominator > 0 && denominator <= Int64(Int32.max) ? CMTime(value: numerator, timescale: Int32(denominator)) : .invalid }
    var frames30: Int64? {
        guard numerator >= 0, denominator > 0,denominator <= 1_000_000_000,
              numerator <= 7_200 * denominator else{return nil}
        let f=numerator.multipliedReportingOverflow(by:30)
        guard !f.overflow && f.partialValue % denominator==0 else{return nil}
        return f.partialValue/denominator
    }
}
struct VideoInfo: Decodable { let duration: Tick; let timing: String; let frameRate: Tick? }
struct SourceInfo: Decodable { let assetId: String; let video: VideoInfo?; let audio: AudioInfo? }
struct AudioInfo: Decodable { let channels:Int; let sampleRate:Int }
struct Clip: Decodable, Identifiable { let id:String; let assetId:String; let start:Tick;let end:Tick;let muted:Bool;let gainMilliDb:Int }
struct TimelineDocument: Decodable { let frameRate:Tick; let width:Int;let height:Int;let sources:[SourceInfo];let clips:[Clip];let voiceover:VoiceoverInfo? }
struct VoiceoverInfo: Decodable { let assetId:String }
struct AssetReceipt: Decodable, Identifiable { let id:String;let label:String; let mediaType:String;let bytes:Int64;let sha256:String;let storage:String }
struct ProjectState: Decodable {
    let id:String;let title:String;let imported:Bool; let revision:String;let document:TimelineDocument;let assets:[AssetReceipt];let missing:[String]
    func label(_ id:String) -> String { assets.first{$0.id==id}?.label ?? "Original" }
    func source(_ id:String)->SourceInfo? { document.sources.first{$0.assetId==id} }
}
struct ProjectSummary: Decodable, Identifiable { let id:String;let title:String;let imported:Bool }
struct NativeProbe: Codable {
    let assetId:String;let width:Int;let height:Int;let videoStream:Int;let frames:Int64
    let audioStream:Int;let audioChannels:Int;let audioSamples:Int64;let audioCodec:String;let audioOffsetSamples:Int64
}
struct AudioSlice: Decodable { let assetId:String;let sourceStartSample:Int64;let sourceEndSample:Int64;let outputStartSample:Int64;let outputEndSample:Int64;let gainMilliDb:Int }
struct Segment: Decodable {
    let clipId:String;let assetId:String;let sourceFirstFrame:Int64;let sourceEndFrame:Int64
    let outputFirstFrame:Int64;let outputEndFrame:Int64;let outputFirstSample:Int64;let outputEndSample:Int64
    let originalAudio:AudioSlice?
}
struct RenderPlan: Decodable { let frameRate:Tick;let width:Int;let height:Int;let sampleRate:Int;let frames:Int64;let samples:Int64;let segments:[Segment];let voiceover:AudioSlice? }
struct Admitted: Decodable { let revision:String;let plan:RenderPlan }
struct PendingOutput: Codable, Identifiable {
    let path:String;let digest:String;let video:Bool
    var id:String{path}
    var filename:String{video ? "CUT-export.mp4":"CUT-project.g6project"}
}
final class Cancellation {
    private let lock=NSLock(); private var stopped=false
    func cancel(){lock.lock();stopped=true;lock.unlock()}
    var isCancelled:Bool{lock.lock();defer{lock.unlock()};return stopped}
    func check()throws{if isCancelled{throw CutFailure("Operation cancelled; previous originals and project revisions are unchanged.")}}
}
