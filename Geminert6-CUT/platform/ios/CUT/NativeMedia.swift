import Foundation
import AVFoundation
import AudioToolbox
import CoreMedia
import CoreVideo
import VideoToolbox

/// Source-level AVFoundation implementation. Native device qualification is
/// mandatory; never equate successful Go planning or Swift compilation with
/// rendered media. Only the exact 720p30 profile enters this path.
enum NativeMedia {
    static let width=1280,height=720,maxFrames:Int64=3600,sampleRate:Int64=48_000
    private static let frameScale:Int32=30
    private static let sampleScale:Int32=48_000
    struct Original { let url:URL;let pcm:Data;let proof:NativeProbe }
    struct AudioDecoded { let data:Data;let channels:Int;let samples:Int64;let offset:Int64 }
    struct Verified { let frames:Int64;let samples:Int64 }
    static func frameTime(_ n:Int64)->CMTime{CMTime(value:n,timescale:frameScale)}
    static func audioTime(_ n:Int64)->CMTime{CMTime(value:n,timescale:sampleScale)}
    static func exact(_ time:CMTime,_ scaled:CMTime)->Bool{time.isNumeric && CMTimeCompare(time,scaled)==0}
    static func sampleIndex(_ time:CMTime)throws ->Int64 {
        try require(time.isNumeric && abs(time.seconds)<=125,"Audio timestamp exceeds the native profile.")
        let n=CMTimeConvertScale(time,timescale:sampleScale,method:.roundHalfAwayFromZero).value
        try require(exact(time,audioTime(n)),"Audio timestamp is off the 48 kHz sample grid.");return n
    }
    static func mp4(_ url:URL,allowQuickTime:Bool=false)throws ->String{
        let file=try FileHandle(forReadingFrom:url);defer{try? file.close()}
        guard let bytes=try file.read(upToCount:12),bytes.count==12 else{throw CutFailure("Incomplete MP4 header.")}
        let a=[UInt8](bytes)
        let size=Int(a[0])<<24|Int(a[1])<<16|Int(a[2])<<8|Int(a[3])
        let info=try url.resourceValues(forKeys:[.fileSizeKey])
        try require(size>=16 && size<=(info.fileSize ?? 0) && Array(a[4...7])==Array("ftyp".utf8),"The selected source needs a qualified MP4 file.")
        let brand=String(bytes:a[8...11],encoding:.ascii) ?? ""
        if allowQuickTime && brand=="qt  "{return "video/quicktime"}
        try require(["isom","iso2","iso3","iso4","iso5","iso6","mp41","mp42","avc1","M4V "].contains(brand),"Only a qualified ordinary MP4 container is admitted.")
        return "video/mp4"
    }
    static func restrictedOptions(_ mime:String?=nil)->[String:Any]{
        var options:[String:Any]=[AVURLAssetPreferPreciseDurationAndTimingKey:true,
           AVURLAssetReferenceRestrictionsKey:NSNumber(value:AVAssetReferenceRestrictions.forbidAll.rawValue),
           AVURLAssetShouldSupportAliasDataReferencesKey:false,AVURLAssetAllowsCellularAccessKey:false,
           AVURLAssetAllowsConstrainedNetworkAccessKey:false,AVURLAssetAllowsExpensiveNetworkAccessKey:false]
        if #available(iOS 17.0,*),let mime=mime{options[AVURLAssetOverrideMIMETypeKey]=mime}
        return options
    }
    static func open(_ url:URL,allowQuickTime:Bool=false)throws ->AVURLAsset{
        try require(url.isFileURL,"Only the private local original can be opened.")
        let info=try url.resourceValues(forKeys:[.isRegularFileKey,.isSymbolicLinkKey,.fileSizeKey])
        try require(info.isRegularFile==true && info.isSymbolicLink != true && (info.fileSize ?? 0)>0 && Int64(info.fileSize ?? 0)<=PrivateFiles.assetLimit,"Missing or oversized private MP4.")
        let mime=try mp4(url,allowQuickTime:allowQuickTime);return AVURLAsset(url:url,options:restrictedOptions(mime))
    }
    private static func fd(_ track:AVAssetTrack)throws ->CMFormatDescription{
        try require(track.formatDescriptions.count==1,"Format changes require a separately qualified adapter.")
        // AVAssetTrack.formatDescriptions contains Core Media format
        // descriptions by API contract.
        return track.formatDescriptions[0] as! CMFormatDescription
    }
    private static func hasColor(_ desc:CMFormatDescription,_ key:CFString,_ expected:CFString)->Bool {
        guard let value=CMFormatDescriptionGetExtension(desc,extensionKey:key) as? String else{return false}
        return value==expected as String
    }
    static func validateVideo(_ track:AVAssetTrack)throws {
        let desc=try fd(track),dims=CMVideoFormatDescriptionGetDimensions(desc)
        try require(track.mediaType == .video && CMFormatDescriptionGetMediaSubType(desc)==kCMVideoCodecType_H264 &&
            Int(dims.width)==width && Int(dims.height)==height && track.preferredTransform.isIdentity &&
            track.naturalSize==CGSize(width:CGFloat(width),height:CGFloat(height)) && exact(track.timeRange.start,.zero),
            "Native import requires unrotated, zero-origin 1280 × 720 AVC video.")
        let presentation=CMVideoFormatDescriptionGetPresentationDimensions(desc,usePixelAspectRatio:true,useCleanAperture:true)
        try require(presentation==CGSize(width:CGFloat(width),height:CGFloat(height)),"Non-square pixel or cropped aperture is outside the native profile.")
        try require(hasColor(desc,kCMFormatDescriptionExtension_ColorPrimaries,kCMFormatDescriptionColorPrimaries_ITU_R_709_2) &&
                    hasColor(desc,kCMFormatDescriptionExtension_TransferFunction,kCMFormatDescriptionTransferFunction_ITU_R_709_2) &&
                    hasColor(desc,kCMFormatDescriptionExtension_YCbCrMatrix,kCMFormatDescriptionYCbCrMatrix_ITU_R_709_2),
                    "Only explicitly tagged Rec.709 SDR material is admitted.")
        if let full=CMFormatDescriptionGetExtension(desc,extensionKey:kCMFormatDescriptionExtension_FullRangeVideo) as? NSNumber {
            try require(!full.boolValue,"Full-range input needs a qualified conversion.")
        }
        // Verify AVC SPS profile is an 8-bit 4:2:0 class; High10/422/etc.
        // are not admitted as if requesting NV12 had proved the original.
        var count=0
        let status=CMVideoFormatDescriptionGetH264ParameterSetAtIndex(desc,parameterSetIndex:0,parameterSetPointerOut:nil,parameterSetSizeOut:nil,parameterSetCountOut:&count,nalUnitHeaderLengthOut:nil)
        try require(status==noErr && count>0 && count<=64,"AVC parameter sets unavailable.")
        var sps=false
        for i in 0..<count {
            var pointer:UnsafePointer<UInt8>?;var length=0
            let rc=CMVideoFormatDescriptionGetH264ParameterSetAtIndex(desc,parameterSetIndex:i,parameterSetPointerOut:&pointer,parameterSetSizeOut:&length,parameterSetCountOut:nil,nalUnitHeaderLengthOut:nil)
            guard rc==noErr,let p=pointer,length>0 else{throw CutFailure("AVC parameter set incomplete.")}
            if (p[0]&0x1f)==7 {
                try require(length>=4 && [UInt8(66),77,88,100].contains(p[1]),"AVC high bit-depth or unqualified profile.")
                sps=true
            }
        }
        try require(sps,"No AVC SPS.")
    }
    static func validateAudio(_ track:AVAssetTrack)throws ->Int {
        let desc=try fd(track)
        guard let spec=CMAudioFormatDescriptionGetStreamBasicDescription(desc)?.pointee else{throw CutFailure("Audio format unavailable.")}
        try require(track.mediaType == .audio && spec.mFormatID==kAudioFormatMPEG4AAC && spec.mSampleRate==48_000 &&
                    (spec.mChannelsPerFrame==1 || spec.mChannelsPerFrame==2),
                    "Only mono/stereo 48 kHz AAC originals are supported.")
        return Int(spec.mChannelsPerFrame)
    }
    private static func tracks(_ asset:AVAsset)throws ->(AVAssetTrack,AVAssetTrack?) {
        // Order must match portable selected stream IDs: 0 video, optional 1 audio.
        let all=asset.tracks
        try require((all.count==1 || all.count==2) && all[0].mediaType == .video &&
                    (all.count==1 || all[1].mediaType == .audio),"Choose one video stream and at most one AAC audio stream.")
        return (all[0],all.count==2 ? all[1]:nil)
    }
    static func video(_ asset:AVAsset,_ track:AVAssetTrack,source:Bool,cancel:Cancellation,consume:((Int64,CVPixelBuffer)throws->Void)?=nil)throws ->Int64 {
        try validateVideo(track)
        let reader=try AVAssetReader(asset:asset)
        let output=AVAssetReaderTrackOutput(track:track,outputSettings:[
            kCVPixelBufferPixelFormatTypeKey as String:Int(kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange)])
        output.alwaysCopiesSampleData=false;try require(reader.canAdd(output),"Video decoder cannot be configured.")
        reader.add(output);try require(reader.startReading(),"Native video decoder did not start.")
        var frames:Int64=0
        defer{if reader.status == .reading{reader.cancelReading()}}
        while true{
            try cancel.check()
            let got:Bool=try autoreleasepool {
                guard let sample=output.copyNextSampleBuffer()else{return false}
                try require(frames<maxFrames && exact(CMSampleBufferGetPresentationTimeStamp(sample),frameTime(frames)) &&
                    CMSampleBufferGetNumSamples(sample)==1,"Video decode is not exact zero-origin 30 fps.")
                guard let pixel=CMSampleBufferGetImageBuffer(sample)else{throw CutFailure("Native decoder produced no video frame.")}
                try require(CVPixelBufferGetPixelFormatType(pixel)==kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange &&
                    CVPixelBufferGetWidth(pixel)==width && CVPixelBufferGetHeight(pixel)==height && CVPixelBufferGetPlaneCount(pixel)==2,
                    "Native decoder produced an unqualified frame.")
                try consume?(frames,pixel);frames+=1;return true
            }
            if !got{break}
        }
        try cancel.check();try require(reader.status == .completed && frames>0,"Video decode did not complete.")
        if source{try require(exact(track.timeRange.duration,frameTime(frames)),"Container and decoded frame duration differ.")}
        return frames
    }
    static func audio(_ asset:AVAsset,_ track:AVAssetTrack,source:Bool,cancel:Cancellation)throws ->AudioDecoded {
        let channels=try validateAudio(track)
        let reader=try AVAssetReader(asset:asset)
        let output=AVAssetReaderTrackOutput(track:track,outputSettings:[
            AVFormatIDKey:kAudioFormatLinearPCM, AVSampleRateKey:48_000, AVNumberOfChannelsKey:channels,
            AVLinearPCMBitDepthKey:16, AVLinearPCMIsFloatKey:false, AVLinearPCMIsBigEndianKey:false, AVLinearPCMIsNonInterleaved:false])
        output.alwaysCopiesSampleData=false;try require(reader.canAdd(output),"PCM decoder cannot be configured.")
        reader.add(output);try require(reader.startReading(),"Native audio decoder did not start.")
        var data=Data(), samples:Int64=0,offset:Int64=0
        defer{if reader.status == .reading{reader.cancelReading()}}
        while true{
            try cancel.check()
            let got:Bool=try autoreleasepool{
                guard let sample=output.copyNextSampleBuffer()else{return false}
                let n=Int64(CMSampleBufferGetNumSamples(sample))
                guard let fmt=CMSampleBufferGetFormatDescription(sample), let stream=CMAudioFormatDescriptionGetStreamBasicDescription(fmt)?.pointee,
                      let block=CMSampleBufferGetDataBuffer(sample) else{throw CutFailure("Decoded PCM buffer unavailable.")}
                try require(stream.mFormatID==kAudioFormatLinearPCM && stream.mSampleRate==48_000 &&
                    stream.mChannelsPerFrame==UInt32(channels) && stream.mBitsPerChannel==16 &&
                    stream.mBytesPerFrame==UInt32(channels*2) && (stream.mFormatFlags & kAudioFormatFlagIsFloat)==0 &&
                    (stream.mFormatFlags & kAudioFormatFlagIsBigEndian)==0 && (stream.mFormatFlags & kAudioFormatFlagIsNonInterleaved)==0 &&
                    (stream.mFormatFlags & kAudioFormatFlagIsSignedInteger) != 0,"Noninterleaved or unsupported decoded PCM.")
                let pts=try sampleIndex(CMSampleBufferGetPresentationTimeStamp(sample))
                if samples==0{offset=pts}
                try require(n>0 && samples+n<=maxFrames*1600+1024 && pts==offset+samples,"Discontinuous audio clock.")
                let byteCount=Int(n)*channels*2
                try require(CMBlockBufferGetDataLength(block)==byteCount,"Decoded PCM byte count differs.")
                var bytes=Data(count:byteCount)
                let rc=bytes.withUnsafeMutableBytes{(buffer:UnsafeMutableRawBufferPointer) in CMBlockBufferCopyDataBytes(block,atOffset:0,dataLength:byteCount,destination:buffer.baseAddress!)}
                try require(rc==kCMBlockBufferNoErr,"PCM buffer copy failed.")
                data.append(bytes);samples+=n;return true
            }
            if !got{break}
        }
        try cancel.check();try require(reader.status == .completed && samples>0,"Audio decode did not complete.")
        if source{try require(exact(track.timeRange.duration,audioTime(samples)) && exact(track.timeRange.start,audioTime(offset)),"AAC presentation and decoded sample duration differ.")}
        return AudioDecoded(data:data,channels:channels,samples:samples,offset:offset)
    }
    static func probe(_ url:URL,id:String,cancel:Cancellation)throws ->Original {
        let asset=try open(url);let (v,a)=try tracks(asset)
        let frames=try video(asset,v,source:true,cancel:cancel)
        let pcm:AudioDecoded?=try a.map{try audio(asset,$0,source:true,cancel:cancel)}
        let proof=NativeProbe(assetId:id,width:width,height:height,videoStream:0,frames:frames,
                audioStream:pcm==nil ? 0:1,audioChannels:pcm?.channels ?? 0,audioSamples:pcm?.samples ?? 0,
                audioCodec:pcm==nil ? "":"aac",audioOffsetSamples:pcm?.offset ?? 0)
        return Original(url:url,pcm:pcm?.data ?? Data(),proof:proof)
    }
    static func signature(_ p:CVPixelBuffer)throws ->[UInt8] {
        let lock=CVPixelBufferLockBaseAddress(p,.readOnly);try require(lock==kCVReturnSuccess,"Cannot read decoded YUV planes.")
        defer{CVPixelBufferUnlockBaseAddress(p,.readOnly)}
        guard let y=CVPixelBufferGetBaseAddressOfPlane(p,0)?.assumingMemoryBound(to:UInt8.self),
              let uv=CVPixelBufferGetBaseAddressOfPlane(p,1)?.assumingMemoryBound(to:UInt8.self) else {throw CutFailure("Decoded frame planes unavailable.")}
        let ystride=CVPixelBufferGetBytesPerRowOfPlane(p,0),uvstride=CVPixelBufferGetBytesPerRowOfPlane(p,1)
        try require(ystride>=width && uvstride>=width && CVPixelBufferGetHeightOfPlane(p,0)>=height && CVPixelBufferGetHeightOfPlane(p,1)>=height/2,"Decoded plane geometry differs.")
        var result=[UInt8](repeating:0,count:432)
        for p in 0..<3 {
            let span=p==0 ? 80:40
            for row in 0..<9{for col in 0..<16{
                var sum=0
                for dy in 0..<4{for dx in 0..<4{
                    let yy=row*span+span/8+dy*span/4,xx=col*span+span/8+dx*span/4
                    sum+=p==0 ? Int(y[yy*ystride+xx]):Int(uv[yy*uvstride+2*xx+p-1])
                }}
                result[p*144+row*16+col]=UInt8(sum/16)
            }}
        }
        return result
    }
    static func compareSignature(_ expected:[UInt8],_ actual:[UInt8])throws {
        try require(expected.count==432 && actual.count==432,"Frame evidence dimensions differ.")
        for plane in 0..<3{
            var sum=0,high=0
            for i in (plane*144)..<((plane+1)*144){let d=abs(Int(expected[i])-Int(actual[i]));sum+=d;if d>28{high+=1}}
            try require(sum<=1440 && high<=144/7,"Independently decoded frame differs from its selected original.")
        }
    }
    static func sample(_ data:Data,_ index:Int)->Int{
        let n=UInt16(data[index])|UInt16(data[index+1])<<8;return Int(Int16(bitPattern:n))
    }
    static func writeSample(_ value:Int,_ output:inout Data,_ i:Int){
        let n=UInt16(bitPattern:Int16(clamping:value));output[i]=UInt8(truncatingIfNeeded:n);output[i+1]=UInt8(truncatingIfNeeded:n>>8)
    }
    static func scale(_ value:Int,_ milliDB:Int)->Int{Int(max(-32768,min(32767,(Double(value)*pow(10,Double(milliDB)/20_000)).rounded())))}
    static func mixedPCM(_ plan:RenderPlan,_ originals:[String:Original],cancel:Cancellation)throws ->Data{
        try require(plan.samples>0 && plan.samples<=maxFrames*1600 && plan.voiceover==nil,"Native audio profile only supports bounded selected original audio.")
        var mixed=Data(count:Int(plan.samples)*4)
        for seg in plan.segments {
            try cancel.check();guard let slice=seg.originalAudio else{continue}
            guard let item=originals[slice.assetId]else{throw CutFailure("Selected original audio missing.")}
            let channels=item.proof.audioChannels,count=slice.outputEndSample-slice.outputStartSample
            try require((channels==1 || channels==2) && count>0 &&
                    slice.outputStartSample>=seg.outputFirstSample && slice.outputEndSample<=seg.outputEndSample &&
                    slice.outputStartSample>=0 && slice.outputEndSample<=plan.samples &&
                    slice.sourceStartSample>=0 && slice.sourceEndSample<=item.proof.audioSamples &&
                    slice.sourceEndSample-slice.sourceStartSample==count,
                    "Audio plan exceeds its selected decoded samples.")
            let input=item.pcm
            for n in 0..<Int(count){
                if n%4096==0{try cancel.check()}
                let at=Int(slice.sourceStartSample)*channels*2+n*channels*2,to=Int(slice.outputStartSample)*4+n*4
                let l=scale(sample(input,at),slice.gainMilliDb),r=channels==2 ? scale(sample(input,at+2),slice.gainMilliDb):l
                writeSample(l,&mixed,to);writeSample(r,&mixed,to+2)
            }
        }
        return mixed
    }
    static func comparePCM(_ expected:Data,_ decoded:Data,cancel:Cancellation)throws {
        try require(expected.count%4==0 && decoded.count%4==0 && abs(expected.count-decoded.count)<=4096,"AAC sample length differs.")
        var at=0;let shared=min(expected.count,decoded.count)
        while at<shared{
            try cancel.check()
            let end=min(shared,at+8192);var reference:Double=0,error:Double=0
            for i in stride(from:at,to:end,by:2){let x=sample(expected,i),d=x-sample(decoded,i);reference+=Double(x*x);error+=Double(d*d)}
            let n=Double((end-at)/2)
            try require(sqrt(error/n)<=max(220,sqrt(reference/n)*0.40),"AAC verification found materially shifted or different audio.")
            at=end
        }
        let tail=expected.count>decoded.count ? expected:decoded
        for i in stride(from:shared,to:tail.count,by:2){try require(abs(sample(tail,i))<=1000,"Non-silent AAC priming or padding would alter the cut.")}
    }
    private static func waitReady(_ input:AVAssetWriterInput,_ writer:AVAssetWriter,cancel:Cancellation)throws{
        let deadline=ProcessInfo.processInfo.systemUptime+30
        while !input.isReadyForMoreMediaData {
            try cancel.check()
            try require(writer.status == .writing && ProcessInfo.processInfo.systemUptime<deadline,"Native writer stalled or failed.")
            Thread.sleep(forTimeInterval:0.008)
        }
        try cancel.check()
    }
    private static func finish(_ writer:AVAssetWriter,cancel:Cancellation)throws {
        let signal=DispatchSemaphore(value:0);writer.finishWriting{signal.signal()}
        let deadline=ProcessInfo.processInfo.systemUptime+60
        while signal.wait(timeout:.now()+0.05) == .timedOut {
            if cancel.isCancelled || ProcessInfo.processInfo.systemUptime>deadline {
                writer.cancelWriting();throw CutFailure("Native writer did not complete safely.")
            }
        }
        try cancel.check();try require(writer.status == .completed,"Native writer failed: "+(writer.error?.localizedDescription ?? "unknown"))
    }
    static func writeVideo(_ plan:RenderPlan,_ originals:[String:Original],destination:URL,cancel:Cancellation,progress:(String)->Void)throws ->[[UInt8]]{
        let writer=try AVAssetWriter(outputURL:destination,fileType:.mp4)
        let input=AVAssetWriterInput(mediaType:.video,outputSettings:[
            AVVideoCodecKey:AVVideoCodecType.h264, AVVideoWidthKey:width, AVVideoHeightKey:height,
            AVVideoCompressionPropertiesKey:[AVVideoAverageBitRateKey:5_000_000,AVVideoMaxKeyFrameIntervalKey:60,
                AVVideoExpectedSourceFrameRateKey:30,AVVideoAllowFrameReorderingKey:false,AVVideoProfileLevelKey:kVTProfileLevel_H264_Baseline_AutoLevel as String],
            AVVideoColorPropertiesKey:[AVVideoColorPrimariesKey:AVVideoColorPrimaries_ITU_R_709_2,
                AVVideoTransferFunctionKey:AVVideoTransferFunction_ITU_R_709_2,AVVideoYCbCrMatrixKey:AVVideoYCbCrMatrix_ITU_R_709_2]])
        input.expectsMediaDataInRealTime=false;input.mediaTimeScale=frameScale
        let adaptor=AVAssetWriterInputPixelBufferAdaptor(assetWriterInput:input,sourcePixelBufferAttributes:[
            kCVPixelBufferWidthKey as String:width,kCVPixelBufferHeightKey as String:height,
            kCVPixelBufferPixelFormatTypeKey as String:Int(kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange)])
        try require(writer.canAdd(input),"Device lacks the native H.264 encoder profile.")
        writer.add(input);try require(writer.startWriting(),"H.264 writer did not start.");writer.startSession(atSourceTime:.zero)
        var signatures=[[UInt8]](),scan:Int64=0
        defer{if writer.status == .writing{writer.cancelWriting()}}
        for (i,segment) in plan.segments.enumerated(){
            guard let original=originals[segment.assetId]else{throw CutFailure("Missing selected original.")}
            try require(segment.sourceFirstFrame>=0 && segment.sourceEndFrame>segment.sourceFirstFrame &&
                segment.sourceEndFrame<=original.proof.frames && segment.outputFirstFrame==Int64(signatures.count) &&
                segment.outputEndFrame-segment.outputFirstFrame==segment.sourceEndFrame-segment.sourceFirstFrame,
                "Non-exact native video cut.")
            scan+=original.proof.frames;try require(scan<=21_600,"Repeated source decoding cap; shorten the render.")
            progress("Rendering clip \(i+1) of \(plan.segments.count)")
            let asset=try open(original.url);let (track,_)=try tracks(asset)
            let decoded=try video(asset,track,source:true,cancel:cancel){index,pixel in
                if index>=segment.sourceFirstFrame && index<segment.sourceEndFrame{
                    let frame=segment.outputFirstFrame+index-segment.sourceFirstFrame
                    try require(frame==Int64(signatures.count),"Unexpected selected frame order.")
                    let evidence=try signature(pixel);try waitReady(input,writer,cancel:cancel)
                    try require(adaptor.append(pixel,withPresentationTime:frameTime(frame)),"Native frame encoder rejected input.")
                    signatures.append(evidence)
                }
            }
            try require(decoded==original.proof.frames && Int64(signatures.count)==segment.outputEndFrame,"Native selected frame count differs.")
        }
        try require(Int64(signatures.count)==plan.frames,"Native render frame count differs.")
        writer.endSession(atSourceTime:frameTime(plan.frames));input.markAsFinished();try finish(writer,cancel:cancel);return signatures
    }
    private static func pcmFormat()throws ->CMAudioFormatDescription{
        var stream=AudioStreamBasicDescription(mSampleRate:48_000,mFormatID:kAudioFormatLinearPCM,
                mFormatFlags:kAudioFormatFlagIsSignedInteger|kAudioFormatFlagIsPacked,mBytesPerPacket:4,mFramesPerPacket:1,mBytesPerFrame:4,mChannelsPerFrame:2,mBitsPerChannel:16,mReserved:0)
        var format:CMAudioFormatDescription?
        let rc=CMAudioFormatDescriptionCreate(allocator:kCFAllocatorDefault,asbd:&stream,layoutSize:0,layout:nil,magicCookieSize:0,magicCookie:nil,extensions:nil,formatDescriptionOut:&format)
        guard rc==noErr,let result=format else{throw CutFailure("PCM format description unavailable.")};return result
    }
    private static func pcmBuffer(_ data:Data,first:Int64,count:Int,format:CMAudioFormatDescription)throws ->CMSampleBuffer{
        let bytes=count*4
        try require(data.count==bytes,"Invalid PCM sample count.")
        var block:CMBlockBuffer?
        let rc=CMBlockBufferCreateWithMemoryBlock(allocator:kCFAllocatorDefault,memoryBlock:nil,blockLength:bytes,blockAllocator:kCFAllocatorDefault,customBlockSource:nil,offsetToData:0,dataLength:bytes,flags:kCMBlockBufferAssureMemoryNowFlag,blockBufferOut:&block)
        guard rc==kCMBlockBufferNoErr,let b=block else{throw CutFailure("PCM memory buffer unavailable.")}
        let copy=data.withUnsafeBytes{(buffer:UnsafeRawBufferPointer) in CMBlockBufferReplaceDataBytes(with:buffer.baseAddress!,blockBuffer:b,offsetIntoDestination:0,dataLength:bytes)}
        try require(copy==kCMBlockBufferNoErr,"PCM sample buffer copy failed.")
        var timing=CMSampleTimingInfo(duration:audioTime(1),presentationTimeStamp:audioTime(first),decodeTimeStamp:.invalid)
        var size=4;var output:CMSampleBuffer?
        let result=CMSampleBufferCreateReady(allocator:kCFAllocatorDefault,dataBuffer:b,formatDescription:format,sampleCount:count,sampleTimingEntryCount:1,sampleTimingArray:&timing,sampleSizeEntryCount:1,sampleSizeArray:&size,sampleBufferOut:&output)
        guard result==noErr,let sample=output else{throw CutFailure("PCM timing buffer unavailable.")}
        return sample
    }
    static func writeAudio(_ pcm:Data,samples:Int64,destination:URL,cancel:Cancellation)throws{
        let writer=try AVAssetWriter(outputURL:destination,fileType:.m4a)
        let format=try pcmFormat()
        let input=AVAssetWriterInput(mediaType:.audio,outputSettings:[AVFormatIDKey:kAudioFormatMPEG4AAC,
            AVSampleRateKey:48_000,AVNumberOfChannelsKey:2,AVEncoderBitRateKey:160_000],sourceFormatHint:format)
        input.expectsMediaDataInRealTime=false;try require(writer.canAdd(input),"AAC writer profile unavailable.")
        writer.add(input);try require(writer.startWriting(),"AAC writer could not start.");writer.startSession(atSourceTime:.zero)
        defer{if writer.status == .writing{writer.cancelWriting()}}
        var at:Int64=0
        while at<samples{
            try waitReady(input,writer,cancel:cancel);let count=Int(min(1024,samples-at))
            let data=pcm.subdata(in:Int(at)*4..<Int(at)*4+count*4)
            let buffer=try pcmBuffer(data,first:at,count:count,format:format)
            try require(input.append(buffer),"Native AAC writer refused a PCM buffer.")
            at+=Int64(count)
        }
        writer.endSession(atSourceTime:audioTime(samples));input.markAsFinished();try finish(writer,cancel:cancel)
    }
    static func combine(_ visual:URL,_ sound:URL,output:URL,plan:RenderPlan,cancel:Cancellation)throws {
        // Only newly generated native streams are passed to this composition.
        // The original's discarded compressed packets cannot enter it.
        let v=AVURLAsset(url:visual,options:restrictedOptions("video/mp4"))
        let a=AVURLAsset(url:sound,options:restrictedOptions("audio/mp4"))
        try require(v.tracks.count==1 && a.tracks.count==1 && v.tracks[0].mediaType == .video && a.tracks[0].mediaType == .audio,"Unexpected encoded tracks.")
        let duration=frameTime(plan.frames),soundDuration=audioTime(plan.samples)
        try require(exact(v.tracks[0].timeRange.start,.zero) && exact(v.tracks[0].timeRange.duration,duration) &&
            exact(a.tracks[0].timeRange.start,.zero) && CMTimeCompare(a.tracks[0].timeRange.duration,soundDuration)>=0 &&
            CMTimeCompare(a.tracks[0].timeRange.duration,audioTime(plan.samples+1024))<=0,"Encoded track duration, origin or AAC priming not qualified.")
        let composition=AVMutableComposition()
        guard let video=composition.addMutableTrack(withMediaType:.video,preferredTrackID:kCMPersistentTrackID_Invalid),
              let audio=composition.addMutableTrack(withMediaType:.audio,preferredTrackID:kCMPersistentTrackID_Invalid) else{throw CutFailure("Native mux tracks unavailable.")}
        try video.insertTimeRange(CMTimeRange(start:.zero,duration:duration),of:v.tracks[0],at:.zero)
        try audio.insertTimeRange(CMTimeRange(start:.zero,duration:soundDuration),of:a.tracks[0],at:.zero)
        guard let session=AVAssetExportSession(asset:composition,presetName:AVAssetExportPresetPassthrough),
              session.supportedFileTypes.contains(.mp4) else{throw CutFailure("Native MP4 mux path unavailable.")}
        session.outputURL=output;session.outputFileType = .mp4;session.timeRange=CMTimeRange(start:.zero,duration:duration)
        session.shouldOptimizeForNetworkUse=false
        let done=DispatchSemaphore(value:0);session.exportAsynchronously{done.signal()}
        let deadline=ProcessInfo.processInfo.systemUptime+90
        while done.wait(timeout:.now()+0.05) == .timedOut {
            if cancel.isCancelled || ProcessInfo.processInfo.systemUptime>deadline{session.cancelExport();throw CutFailure("Native MP4 finalization stopped.")}
        }
        try cancel.check();try require(session.status == .completed,"Native MP4 mux failed: "+(session.error?.localizedDescription ?? "unknown"))
    }
    static func render(_ plan:RenderPlan,originals:[String:Original],workspace:URL,output:URL,cancel:Cancellation,progress:(String)->Void)throws ->Verified{
        try require(plan.width==width && plan.height==height && plan.frameRate==Tick(numerator:30,denominator:1) && plan.sampleRate==48_000 &&
            plan.frames>0 && plan.frames<=maxFrames && plan.samples==plan.frames*1600 && !plan.segments.isEmpty && plan.segments.count<=64 && plan.voiceover==nil,
            "This native renderer supports only the bounded 720p30 AVC/AAC profile with selected original audio.")
        try require(output.deletingLastPathComponent()==workspace && !FileManager.default.fileExists(atPath:output.path),"Render destination must be a fresh private work file.")
        let visual=workspace.appendingPathComponent("video.mp4"), sound=workspace.appendingPathComponent("audio.m4a")
        do{
            let proof=try writeVideo(plan,originals,destination:visual,cancel:cancel,progress:progress)
            progress("Mixing approved original audio");let pcm=try mixedPCM(plan,originals,cancel:cancel)
            try writeAudio(pcm,samples:plan.samples,destination:sound,cancel:cancel);try combine(visual,sound,output:output,plan:plan,cancel:cancel)
            progress("Independently decoding the rendered MP4")
            let asset=try open(output);let (v,a)=try tracks(asset);guard let audioTrack=a else{throw CutFailure("Rendered AAC track missing.")}
            let frames=try video(asset,v,source:true,cancel:cancel){n,pixel in
                try require(n<Int64(proof.count),"Unexpected extra decoded frame.");try compareSignature(proof[Int(n)],signature(pixel))
            }
            let audio=try audio(asset,audioTrack,source:false,cancel:cancel)
            try require(frames==plan.frames && audio.channels==2 && abs(audio.samples-plan.samples)<=1024 && abs(audio.offset)<=1,"Independent native output timing differs.")
            try comparePCM(pcm,audio.data,cancel:cancel)
            let file=try FileHandle(forWritingTo:output);defer{try? file.close()};try file.synchronize()
            return Verified(frames:frames,samples:audio.samples)
        }catch{try? FileManager.default.removeItem(at:output);throw error}
    }
}
