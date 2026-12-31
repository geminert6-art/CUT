import XCTest
import Foundation
import AVFoundation
@testable import CUT

/// Native runtime tests deliberately do not mock Core Media or the Go binding.
/// A source checkpoint or build-only result is not evidence these passed.
final class NativeQualificationTests:XCTestCase {
    func testExactRationalClockAndAudiblePadding()throws{
        XCTAssertEqual(Tick(numerator:7,denominator:30).frames30,7)
        XCTAssertNil(Tick(numerator:1,denominator:1000).frames30)
        XCTAssertEqual(try NativeMedia.sampleIndex(CMTime(value:640,timescale:48000)),640)
        XCTAssertThrowsError(try NativeMedia.sampleIndex(CMTime(value:1,timescale:1000+1)))
        XCTAssertEqual(NativeMedia.scale(30_000,12_000),32767)
        XCTAssertEqual(NativeMedia.scale(-30_000,12_000),-32768)
        let cancel=Cancellation()
        var expected=Data(count:4096*4),actual=Data(count:4096*4)
        for i in 0..<4096{
            let value=i%80<40 ? 10_000:-10_000
            NativeMedia.writeSample(value,&expected,i*4)
            NativeMedia.writeSample(-value,&expected,i*4+2)
            NativeMedia.writeSample(value*99/100,&actual,i*4)
            NativeMedia.writeSample(-value*99/100,&actual,i*4+2)
        }
        XCTAssertNoThrow(try NativeMedia.comparePCM(expected,actual,cancel:cancel))
        XCTAssertThrowsError(try NativeMedia.comparePCM(expected,Data(count:expected.count),cancel:cancel))
        var same=[UInt8](repeating:90,count:432)
        XCTAssertNoThrow(try NativeMedia.compareSignature(same,same))
        same[144..<288]=ArraySlice([UInt8](repeating:200,count:144))
        XCTAssertThrowsError(try NativeMedia.compareSignature([UInt8](repeating:90,count:432),same))
        var tail=Data(count:5120*4); NativeMedia.writeSample(3000,&tail,4096*4+2)
        XCTAssertThrowsError(try NativeMedia.comparePCM(Data(count:4096*4),tail,cancel:cancel))
        cancel.cancel()
        XCTAssertThrowsError(try NativeMedia.comparePCM(expected,actual,cancel:cancel))
    }
    private func makeFixtureRoot()throws ->(URL,UserDefaults,String){
        let root=FileManager.default.temporaryDirectory.appendingPathComponent("cut-qualification-"+UUID().uuidString,isDirectory:true)
        try FileManager.default.createDirectory(at:root,withIntermediateDirectories:false,attributes:[.posixPermissions:0o700])
        let domain="org.geminert6.cut.qualification."+UUID().uuidString
        return (root,try XCTUnwrap(UserDefaults(suiteName:domain)),domain)
    }
    func testNativePrivateJournalStartsReopensAndPacksEmptyPortable()throws{
        let (root,defaults,domain)=try makeFixtureRoot()
        defer{defaults.removePersistentDomain(forName:domain);try? FileManager.default.removeItem(at:root)}
        let engine=try DeskEngine(root:root,defaults:defaults);try engine.create("Native test")
        let state=try XCTUnwrap(engine.state());XCTAssertTrue(state.document.clips.isEmpty)
        let reopened=try DeskEngine(root:root,defaults:defaults)
        XCTAssertEqual(try reopened.state()?.id,state.id)
        let packed=try reopened.pack(cancel:Cancellation());XCTAssertFalse(packed.video);XCTAssertEqual(packed.digest.count,64)
        let after=try DeskEngine(root:root,defaults:defaults)
        XCTAssertEqual(after.pending?.digest,packed.digest)
        try after.discard();XCTAssertNil(after.pending)
    }
    func testRealDecoderEncoderAndPortableRoundTrip()throws{
        let (root,defaults,domain)=try makeFixtureRoot()
        defer{defaults.removePersistentDomain(forName:domain);try? FileManager.default.removeItem(at:root)}
        let engine=try DeskEngine(root:root,defaults:defaults);try engine.create("Native edited fixtures")
        let bundle=Bundle(for:type(of:self)),cancel=Cancellation()
        for label in ["silent","tone"] {
            let url=try XCTUnwrap(bundle.url(forResource:label,withExtension:"mp4",subdirectory:"GeneratedFixtures"),"Run tools/build-simulator.sh with test fixtures")
            let native=try NativeMedia.probe(url,id:"",cancel:cancel)
            XCTAssertEqual(native.proof.frames,96)
            if label=="tone"{XCTAssertEqual(native.proof.audioSamples,153_600);XCTAssertEqual(native.proof.audioChannels,2)}
            try engine.importVideo(url,cancel:cancel){_ in}
        }
        let seeded=try XCTUnwrap(engine.state())
        XCTAssertEqual(seeded.document.clips.count,2)
        let a=seeded.document.clips[0].id,b=seeded.document.clips[1].id
        try engine.edit(.trim(a,7,61));try engine.edit(.split(a,31))
        try engine.edit(.trim(b,16,80));try engine.edit(.reorder(b,0));try engine.edit(.audio(b,false,-3000))
        try engine.edit(.undo);try engine.edit(.redo)
        let again=try DeskEngine(root:root,defaults:defaults)
        let project=try again.mustProject()
        let plan:RenderPlan=try jsonResult(CUTProjectPlan(project));XCTAssertEqual(plan.frames,118);XCTAssertEqual(plan.samples,188_800)
        let video=try again.render(cancel:cancel){_ in};XCTAssertTrue(video.video)
        let exported=try NativeMedia.probe(URL(fileURLWithPath:video.path),id:"",cancel:cancel)
        XCTAssertEqual(exported.proof.frames,118)
        XCTAssertLessThanOrEqual(abs(exported.proof.audioSamples-188_800),1024)
        try again.discard()
        let documentBefore:String=try result(CUTProjectDocument(project))
        let portable=try again.pack(cancel:cancel)
        let imported=try result(CUTStoreImport(again.store,portable.path),as:String.self)
        try again.open(imported)
        let documentAfter:String=try result(CUTProjectDocument(try again.mustProject()))
        XCTAssertEqual(documentBefore,documentAfter)
    }
    func testSelectedPrivateCopyRejectsLinkAndNonFreshStage()throws{
        let (root,defaults,domain)=try makeFixtureRoot()
        defer{defaults.removePersistentDomain(forName:domain);try? FileManager.default.removeItem(at:root)}
        let a=root.appendingPathComponent("a"),b=root.appendingPathComponent("stage"),link=root.appendingPathComponent("link")
        try Data("original".utf8).write(to:a)
        XCTAssertTrue(FileManager.default.createFile(atPath:b.path,contents:nil))
        try FileManager.default.createSymbolicLink(at:link,withDestinationURL:a)
        XCTAssertThrowsError(try PrivateFiles.copyIntoExisting(link,b,limit:1024,cancel:Cancellation()))
        try PrivateFiles.copyIntoExisting(a,b,limit:1024,cancel:Cancellation());XCTAssertEqual(try Data(contentsOf:b),Data("original".utf8))
        XCTAssertThrowsError(try PrivateFiles.copyIntoExisting(a,b,limit:1024,cancel:Cancellation()))
        XCTAssertEqual(try Data(contentsOf:a),Data("original".utf8))
    }
}
