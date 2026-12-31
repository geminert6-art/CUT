import Foundation
import AVFoundation

/// Actual app-private CUT broker. Calls are serialized on a native work queue
/// by the view model; all Go paths come from this object and Files grants.
final class DeskEngine {
    let root:URL
    let store:NSObject
    private(set) var project:NSObject?
    private(set) var pending:PendingOutput?
    private let defaults:UserDefaults
    private let lastKey="cut.ios.project.v1"
    private var pendingRecord:URL{root.appendingPathComponent("pending-export.json")}
    init(root:URL,defaults:UserDefaults = .standard)throws {
        self.root=root;self.defaults=defaults;self.store=try result(CUTStoreOpen(root.path),as:NSObject.self)
        let cancel=Cancellation()
        let recordInfo=try? pendingRecord.resourceValues(forKeys:[.isRegularFileKey,.isSymbolicLinkKey,.fileSizeKey])
        if recordInfo?.isRegularFile==true, recordInfo?.isSymbolicLink != true, (recordInfo?.fileSize ?? 0)<=8192,
           let raw=try? Data(contentsOf:pendingRecord),let saved=try? JSONDecoder().decode(PendingOutput.self,from:raw),
           let digest=try? result(CUTStoreStageDigest(store,saved.path),as:String.self),digest==saved.digest {
            pending=saved
        }else if recordInfo?.isRegularFile==true && recordInfo?.isSymbolicLink != true{try? FileManager.default.removeItem(at:pendingRecord)}
        try ok(CUTStoreSweep(store,pending?.path ?? ""));try PrivateFiles.sweepWork(root);try cancel.check()
        let list=try projects()
        if let last=defaults.string(forKey:lastKey),list.contains(where:{$0.id==last}){try open(last)}
    }
    func projects()throws->[ProjectSummary]{try jsonResult(CUTStoreList(store))}
    func open(_ id:String)throws{
        let next:NSObject=try result(CUTStoreProject(store,id))
        let state:ProjectState=try jsonResult(CUTProjectState(next))
        project=next;defaults.set(state.id,forKey:lastKey)
    }
    func create(_ title:String)throws{
        let id:String=try result(CUTStoreCreate(store,title));try open(id)
    }
    func state()throws->ProjectState?{
        guard let p=project else{return nil};return try jsonResult(CUTProjectState(p))
    }
    func mustProject()throws->NSObject{guard let p=project else{throw CutFailure("Create or open a project first.")};return p}
    func stage(_ output:Bool)throws->URL{
        let s:String=try result(CUTStoreStage(store,output));return URL(fileURLWithPath:s)
    }
    func removeStage(_ url:URL)throws{try ok(CUTStoreRemoveStage(store,url.path))}
    func original(_ assetId:String)throws->URL{
        let p=try mustProject(),path:String=try result(CUTProjectOriginal(p,assetId));return URL(fileURLWithPath:path)
    }
    func importVideo(_ picked:URL,cancel:Cancellation,progress:(String)->Void)throws {
        let p=try mustProject();let current:ProjectState=try jsonResult(CUTProjectState(p))
        try require(!current.imported,"Imported portable declarations are immutable. Create a new project to add local footage.")
        let selected=try stage(false);defer{try? removeStage(selected)}
        progress("Copying the selected original")
        try PrivateFiles.selectedURL(picked,to:selected,limit:PrivateFiles.assetLimit,cancel:cancel)
        progress("Decoding every selected video/audio sample")
        let original=try NativeMedia.probe(selected,id:"",cancel:cancel)
        try cancel.check();try ok(CUTProjectAddVideo(p,selected.path,picked.lastPathComponent,try jsonString(original.proof)))
    }
    func importPackage(_ picked:URL,cancel:Cancellation)throws{
        let selected=try stage(false);defer{try? removeStage(selected)}
        try PrivateFiles.selectedURL(picked,to:selected,limit:PrivateFiles.packageLimit,cancel:cancel)
        try cancel.check();let id:String=try result(CUTStoreImport(store,selected.path));try open(id)
    }
    enum Edit{case trim(String,Int64,Int64),split(String,Int64),reorder(String,Int),audio(String,Bool,Int),remove(String),undo,redo}
    func edit(_ action:Edit)throws{
        let p=try mustProject()
        switch action{
        case .trim(let id,let a,let b):try ok(CUTProjectTrim(p,id,a,b))
        case .split(let id,let frame):try ok(CUTProjectSplit(p,id,frame))
        case .reorder(let id,let index):try ok(CUTProjectReorder(p,id,index))
        case .audio(let id,let muted,let gain):try ok(CUTProjectAudio(p,id,muted,gain))
        case .remove(let id):try ok(CUTProjectRemove(p,id))
        case .undo:try ok(CUTProjectUndo(p))
        case .redo:try ok(CUTProjectRedo(p))
        }
    }
    private func keep(_ url:URL,video:Bool)throws ->PendingOutput{
        let hash:String=try result(CUTStoreStageDigest(store,url.path))
        let next=PendingOutput(path:url.path,digest:hash,video:video)
        try JSONEncoder().encode(next).write(to:pendingRecord,options:[.atomic,.completeFileProtectionUntilFirstUserAuthentication])
        let handle=try FileHandle(forWritingTo:pendingRecord);defer{try? handle.close()};try handle.synchronize()
        pending=next;return next
    }
    func pack(cancel:Cancellation)throws ->PendingOutput{
        try require(pending==nil,"Save or discard the existing disposable export first.")
        let p=try mustProject(),out=try stage(true)
        do{try cancel.check();try ok(CUTProjectPack(p,out.path));try cancel.check();return try keep(out,video:false)}
        catch{try? removeStage(out);throw error}
    }
    func render(cancel:Cancellation,progress:(String)->Void)throws ->PendingOutput {
        try require(pending==nil,"Save or discard the existing disposable export first.")
        let p=try mustProject(),plan:RenderPlan=try jsonResult(CUTProjectPlan(p))
        try require(plan.width==1280 && plan.height==720 && plan.frameRate==Tick(numerator:30,denominator:1) &&
            plan.frames>0 && plan.frames<=NativeMedia.maxFrames && plan.segments.count<=64 && plan.voiceover==nil,
            "Native rendering admits only the bounded 720p30 AVC/AAC profile without voiceover.")
        let work=try PrivateFiles.makeWork(root);defer{PrivateFiles.disposeWork(work)}
        let output=work.appendingPathComponent("rendered.mp4")
        var originals=[String:NativeMedia.Original](),memory=0,scanned:Int64=0
        for seg in plan.segments {
            try cancel.check()
            if originals[seg.assetId] != nil{continue}
            progress("Qualifying original \(originals.count+1)")
            let source=try original(seg.assetId)
            let proof=try NativeMedia.probe(source,id:seg.assetId,cancel:cancel)
            memory+=proof.pcm.count;scanned+=proof.proof.frames
            try require(memory<=96*1024*1024 && scanned<=21_600,"Native working-set cap reached. Shorten the source set.")
            originals[seg.assetId]=proof
        }
        let proofs=originals.values.map(\.proof).sorted{$0.assetId<$1.assetId}
        let qualified:Admitted=try jsonResult(CUTProjectAdmit(p,try jsonString(proofs)))
        let verified=try NativeMedia.render(qualified.plan,originals:originals,workspace:work,output:output,cancel:cancel,progress:progress)
        try ok(CUTProjectVerify(p,qualified.revision,verified.frames,verified.samples));try cancel.check()
        let out=try stage(false)
        do{
            // Bridge stage paths are app-owned, fresh and already exclusive.
            // Preserve generated media extension while AVFoundation is using it.
            try PrivateFiles.copyIntoExisting(output,out,limit:PrivateFiles.assetLimit,cancel:cancel)
            let sourceHash=try PrivateFiles.digest(output,limit:PrivateFiles.assetLimit,cancel:cancel)
            let destHash:String=try result(CUTStoreStageDigest(store,out.path))
            try require(sourceHash==destHash,"Verified export copy changed.")
            return try keep(out,video:true)
        }catch{try? removeStage(out);throw error}
    }
    func makePickerCopy(cancel:Cancellation)throws ->(URL,URL) {
        guard let saved=pending else{throw CutFailure("No verified private output.")}
        let digest:String=try result(CUTStoreStageDigest(store,saved.path))
        try require(digest==saved.digest,"Verified private export changed.")
        return try PrivateFiles.exportCopy(saved,root:root,cancel:cancel)
    }
    /// Files' destination may not provide a readable user-granted URL. Never
    /// claim provider verification from picker completion alone.
    func verifyPickerDestination(_ destination:URL,cancel:Cancellation)throws {
        guard let saved=pending else{throw CutFailure("No pending output.")}
        let scope=destination.startAccessingSecurityScopedResource();defer{if scope{destination.stopAccessingSecurityScopedResource()}}
        let coordination=NSFileCoordinator(filePresenter:nil);var coordError:NSError?,readError:Error?
        coordination.coordinate(readingItemAt:destination,options:.withoutChanges,error:&coordError){url in
            do{
                let digest=try PrivateFiles.digest(url,limit:PrivateFiles.packageLimit,cancel:cancel)
                try require(digest==saved.digest,"Destination bytes differ from verified private output.")
            }catch{readError=error}
        }
        if let e=coordError{throw e};if let e=readError{throw e}
        try discard()
    }
    func discard()throws{
        guard let saved=pending else{return}
        try removeStage(URL(fileURLWithPath:saved.path));pending=nil
        if FileManager.default.fileExists(atPath:pendingRecord.path){try FileManager.default.removeItem(at:pendingRecord)}
    }
}
