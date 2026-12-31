import SwiftUI
import AVKit
import UniformTypeIdentifiers
import UIKit

private let ink=Color(red:0.061,green:0.066,blue:0.078)
private let panel=Color(red:0.10,green:0.106,blue:0.123)
private let edge=Color(red:0.21,green:0.23,blue:0.26)
private let gold=Color(red:0.84,green:0.75,blue:0.60)
private let grey=Color(red:0.68,green:0.70,blue:0.73)
private let warm=Color(red:0.91,green:0.67,blue:0.58)

private func timecode(_ seconds:Double)->String{
    let ms=Int((seconds*1000).rounded());return String(format:"%02d:%02d.%03d",ms/60_000,(ms/1000)%60,ms%1000)
}

final class DeskModel:ObservableObject {
    // Process-wide serial queue prevents a recreated scene from sweeping
    // stages while the preceding scene is finishing a private operation.
    private static let queue=DispatchQueue(label:"org.geminert6.cut.native")
    private var engine:DeskEngine?
    private var cancel=Cancellation()
    private var previewObserver:Any?
    private var previewID=UUID()
    @Published private(set) var state:ProjectState?
    @Published private(set) var projects=[ProjectSummary]()
    @Published private(set) var busy=false
    @Published private(set) var ready=false
    @Published private(set) var status="Opening private workspace…"
    @Published var issue:String?
    @Published private(set) var selected:String?
    @Published private(set) var player:AVPlayer?
    @Published private(set) var pending:PendingOutput?
    @Published var picker:PickerRequest?
    struct PickerRequest:Identifiable {
        let id=UUID();let work:URL;let url:URL
    }
    struct ViewState {let state:ProjectState?;let projects:[ProjectSummary];let pending:PendingOutput?}
    var clip:Clip?{state?.document.clips.first{$0.id==selected}}
    var selectedIndex:Int?{state?.document.clips.firstIndex{$0.id==selected}}
    var source:SourceInfo?{clip.flatMap{state?.source($0.assetId)}}
    var totalSeconds:Double{state?.document.clips.reduce(0){$0+$1.end.seconds-$1.start.seconds} ?? 0}
    var selectedFrameBounds:(Int64,Int64,Int64)?{
        guard let clip=clip,let video=source?.video,video.timing=="cfr",video.frameRate==Tick(numerator:30,denominator:1),
              let a=clip.start.frames30,let b=clip.end.frames30,let max=video.duration.frames30,b>a,b<=max else{return nil}
        return (a,b,max)
    }
    private func snapshot(_ core:DeskEngine)throws ->ViewState{
        ViewState(state:try core.state(),projects:try core.projects(),pending:core.pending)
    }
    private func apply(_ view:ViewState){
        state=view.state;projects=view.projects;pending=view.pending
        if !((state?.document.clips ?? []).contains{$0.id==selected}){selected=state?.document.clips.first?.id}
    }
    func start(){
        guard !busy,!ready else{return}
        launch("Opening private CUT workspace",work:{_ in
            let core=try DeskEngine(root:PrivateFiles.root());self.engine=core;return try self.snapshot(core)
        },completed:{value in self.ready=true;self.apply(value);self.status="Private workspace • native preview build"})
    }
    private func launch<T>(_ name:String,work:@escaping(Cancellation)throws ->T,completed:@escaping(T)->Void){
        guard !busy else{return}
        stopPreview();busy=true;status=name;let token=Cancellation();cancel=token
        Self.queue.async{
            do{let value=try work(token);DispatchQueue.main.async{self.busy=false;completed(value)}}
            catch{
                // Journal publication can have completed even if durability
                // confirmation failed. Re-read actual state before showing it.
                let actual=try? self.engine.map{try self.snapshot($0)}
                let message=error.localizedDescription
                DispatchQueue.main.async{self.busy=false;if let view=actual{self.apply(view)};self.status=message;self.issue=message}
            }
        }
    }
    private func work(_ message:String,_ edit:@escaping(DeskEngine,Cancellation)throws->Void,finished:String){
        guard ready else{return}
        launch(message,work:{token in
            guard let core=self.engine else{throw CutFailure("Private engine unavailable.")};try edit(core,token);return try self.snapshot(core)
        },completed:{view in self.apply(view);self.status=finished})
    }
    func refresh(){work("Refreshing private projects",{_,_ in},finished:"Private projects")}
    func create(_ name:String){work("Creating project",{core,_ in try core.create(name)},finished:"Private project created")}
    func open(_ id:String){work("Opening project",{core,_ in try core.open(id)},finished:"Project reopened")}
    func edit(_ action:DeskEngine.Edit){work("Saving edit",{core,_ in try core.edit(action)},finished:"Edit autosaved")}
    func select(_ id:String){guard !busy else{return};stopPreview();selected=id}
    func importFile(_ url:URL,video:Bool){
        work(video ? "Copying selected footage":"Verifying portable project",{core,token in
            if video{try core.importVideo(url,cancel:token,progress:self.progress)}else{try core.importPackage(url,cancel:token)}
        },finished:video ? "Original copied, decoded, and saved":"Portable project opened")
    }
    private func progress(_ message:String){DispatchQueue.main.async{if self.busy{self.status=message}}}
    func pack(){
        guard state != nil else{return}
        if pending != nil{save();return}
        work("Packing verified portable project",{core,token in _=try core.pack(cancel:token)},finished:"Portable copy ready. Choose Save.")
    }
    func render(){
        guard let s=state,!s.document.clips.isEmpty else{return}
        if pending != nil{save();return}
        work("Qualifying selected originals",{core,token in _=try core.render(cancel:token,progress:self.progress)},finished:"Native output verified. Choose Save.")
    }
    func save(){
        guard ready,pending != nil,picker==nil else{return}
        launch("Preparing disposable Files export",work:{token in
            guard let core=self.engine else{throw CutFailure("Private engine unavailable.")}
            let (work,url)=try core.makePickerCopy(cancel:token);return PickerRequest(work:work,url:url)
        },completed:{request in self.picker=request;self.status="Choose a Files destination"})
    }
    func pickerEnded(_ request:PickerRequest,destination:URL?){
        picker=nil
        guard let url=destination else{PrivateFiles.disposeWork(request.work);status="Save cancelled; private verified output retained";return}
        work("Verifying selected destination",{core,token in
            defer{PrivateFiles.disposeWork(request.work)}
            do { try core.verifyPickerDestination(url,cancel:token) } catch {throw CutFailure(error.localizedDescription+" The verified private output is retained; destination readback is not confirmed.")}
        },finished:"Saved and destination readback verified")
    }
    func discard(){work("Discarding disposable copy",{core,_ in try core.discard()},finished:"Disposable export discarded; originals unchanged")}
    func cancelWork(){cancel.cancel();status="Stopping at the next safe boundary…"}
    func suspended(){stopPreview();if busy{cancel.cancel()}}
    func preview(){
        guard let c=clip,!(state?.missing.contains(c.assetId) ?? true) else{return}
        launch("Opening verified private original",work:{_ in
            guard let core=self.engine else{throw CutFailure("Private engine unavailable.")};return try NativeMedia.open(core.original(c.assetId),allowQuickTime:true)
        },completed:{asset in
            let player=AVPlayer(playerItem:AVPlayerItem(asset:asset));self.player=player
            player.volume=Float(c.muted ? 0:min(1,pow(10,Double(c.gainMilliDb)/20_000)))
            let generation=UUID();self.previewID=generation
            self.previewObserver=player.addBoundaryTimeObserver(forTimes:[NSValue(time:c.end.cmTime)],queue:.main){
                if self.previewID==generation{self.stopPreview();self.status="Selection playback finished"}
            }
            player.seek(to:c.start.cmTime,toleranceBefore:.zero,toleranceAfter:.zero){finished in
                DispatchQueue.main.async{if finished && self.previewID==generation{player.play()}}
            }
            self.status="Selected original preview • seek may be approximate"+(c.gainMilliDb>0 ? " • preview gain capped at 0 dB":"")
        })
    }
    func stopPreview(){
        previewID=UUID();player?.pause()
        if let token=previewObserver,let active=player{active.removeTimeObserver(token)}
        previewObserver=nil;player=nil
    }
}

struct ExportPicker:UIViewControllerRepresentable{
    let request:DeskModel.PickerRequest
    let completion:(URL?)->Void
    func makeCoordinator()->Coordinator{Coordinator(completion:completion)}
    func makeUIViewController(context:Context)->UIDocumentPickerViewController{
        let picker=UIDocumentPickerViewController(forExporting:[request.url],asCopy:true)
        picker.delegate=context.coordinator;return picker
    }
    func updateUIViewController(_ controller:UIDocumentPickerViewController,context:Context){}
    final class Coordinator:NSObject,UIDocumentPickerDelegate{
        let complete:(URL?)->Void
        init(completion:@escaping(URL?)->Void){complete=completion}
        func documentPicker(_ controller:UIDocumentPickerViewController,didPickDocumentsAt urls:[URL]){complete(urls.first)}
        func documentPickerWasCancelled(_ controller:UIDocumentPickerViewController){complete(nil)}
    }
}
struct DeskButtonStyle:ButtonStyle{
    var accent=false
    func makeBody(configuration:Configuration)->some View{
        configuration.label.font(.system(size:13,weight:.semibold)).frame(maxWidth:.infinity,minHeight:44)
            .padding(.horizontal,8).foregroundColor(accent ? ink:.white)
            .background(accent ? gold:panel).overlay(RoundedRectangle(cornerRadius:8).stroke(accent ? gold:edge,lineWidth:1))
            .clipShape(RoundedRectangle(cornerRadius:8)).opacity(configuration.isPressed ? 0.65:1)
    }
}
struct MonitorSurface:UIViewRepresentable{
    let player:AVPlayer
    func makeUIView(context:Context)->Surface{let view=Surface();view.playerLayer.videoGravity = .resizeAspect;view.playerLayer.player=player;return view}
    func updateUIView(_ view:Surface,context:Context){view.playerLayer.player=player}
    final class Surface:UIView {
        override class var layerClass:AnyClass{AVPlayerLayer.self}
        var playerLayer:AVPlayerLayer{layer as! AVPlayerLayer}
    }
}
struct FrameDialog:View{
    let split:Bool;let minStart:Int64;let maxEnd:Int64;let sourceEnd:Int64;let apply:(Int64,Int64)->Void
    @Environment(\.dismiss) private var dismiss
    @State private var first:String;@State private var last:String
    init(split:Bool,start:Int64,end:Int64,sourceEnd:Int64,apply:@escaping(Int64,Int64)->Void){
        self.split=split;self.minStart=start;self.maxEnd=end;self.sourceEnd=sourceEnd;self.apply=apply
        _first=State(initialValue:String(split ? start+(end-start)/2:start));_last=State(initialValue:String(end))
    }
    private var valid:Bool{guard let a=Int64(first),let b=Int64(last)else{return false};return split ? (a>minStart && a<maxEnd):(a>=0 && b>a && b<=sourceEnd)}
    var body:some View{
        NavigationStack{
            Form{
                Section(split ? "Split at source frame":"Source frames, end exclusive"){
                    TextField(split ? "Frame":"Start",text:$first).keyboardType(.numberPad)
                    if !split{TextField("End",text:$last).keyboardType(.numberPad)}
                }
                Text("30 fps • source contains \(sourceEnd) frames").foregroundStyle(.secondary)
            }.navigationTitle(split ? "Split clip":"Trim clip")
            .toolbar{ToolbarItem(placement:.cancellationAction){Button("Cancel"){dismiss()}}
                ToolbarItem(placement:.confirmationAction){Button("Apply"){if valid,let a=Int64(first),let b=Int64(last){apply(a,b);dismiss()}}.disabled(!valid)}}
        }.preferredColorScheme(.dark)
    }
}
struct GainDialog:View{
    let current:Int;let apply:(Int)->Void
    @Environment(\.dismiss) private var dismiss
    @State private var gain:Double
    init(current:Int,apply:@escaping(Int)->Void){self.current=current;self.apply=apply;_gain=State(initialValue:Double(current)/1000)}
    var body:some View{
        NavigationStack{Form{
            Section("Selected original audio"){Text(String(format:"%+.1f dB",gain)).font(.title2.monospacedDigit());Slider(value:$gain,in:-60...12,step:1)}
            Text("This is non-destructive edit metadata. Native rendering applies the selected gain; playback preview caps gain at 0 dB.").foregroundStyle(.secondary)
        }.navigationTitle("Audio gain").toolbar{
            ToolbarItem(placement:.cancellationAction){Button("Cancel"){dismiss()}}
            ToolbarItem(placement:.confirmationAction){Button("Apply"){apply(Int(gain*1000));dismiss()}}
        }}.preferredColorScheme(.dark)
    }
}

struct DeskView:View{
    @ObservedObject var model:DeskModel
    @Environment(\.scenePhase) private var scene
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var showProjects=false
    @State private var showCreate=false
    @State private var projectTitle="Untitled cut"
    @State private var importing=false
    @State private var importVideo=true
    @State private var confirmRender=false
    @State private var confirmDiscard=false
    @State private var confirmRemove=false
    @State private var showFrame=false
    @State private var splitFrame=false
    @State private var showGain=false
    private var disabled:Bool{!model.ready || model.busy}
    private var portableType:UTType{UTType(filenameExtension:"g6project") ?? .data}
    var body:some View{
        VStack(spacing:12){
            header
            controls
            if sizeClass == .regular {
                HStack(alignment:.top,spacing:16){monitor.frame(maxWidth:.infinity);ScrollView{editing}.frame(maxWidth:.infinity)}
            }else{
                ScrollView{VStack(spacing:16){monitor;editing}}
            }
            statusBar
        }.padding(14).background(ink.ignoresSafeArea()).preferredColorScheme(.dark)
        .task{model.start()}
        .onChange(of:scene){phase in if phase != .active{model.suspended()}}
        .sheet(isPresented:$showProjects){projects}
        .sheet(isPresented:$showFrame){
            if let bounds=model.selectedFrameBounds,let clip=model.clip{
                FrameDialog(split:splitFrame,start:bounds.0,end:bounds.1,sourceEnd:bounds.2){a,b in
                    model.edit(splitFrame ? .split(clip.id,a):.trim(clip.id,a,b))
                }
            }
        }
        .sheet(isPresented:$showGain){
            if let c=model.clip{GainDialog(current:c.gainMilliDb){gain in model.edit(.audio(c.id,c.muted,gain))}}
        }
        .sheet(item:$model.picker){request in ExportPicker(request:request){url in model.pickerEnded(request,destination:url)}.interactiveDismissDisabled(true)}
        .fileImporter(isPresented:$importing,allowedContentTypes:importVideo ? [.mpeg4Movie,.movie]:[portableType,.data],allowsMultipleSelection:false){result in
            switch result{case .failure(let error):model.issue=error.localizedDescription
            case .success(let urls):if let selected=urls.first{model.importFile(selected,video:importVideo)}}
        }
        .alert("New private project",isPresented:$showCreate){TextField("Project name",text:$projectTitle);Button("Create"){model.create(projectTitle)};Button("Cancel",role:.cancel){}}
        .alert("Render a new MP4?",isPresented:$confirmRender){
            Button("Render"){model.render()};Button("Cancel",role:.cancel){}
        } message:{Text("Native AVC/AAC render uses 720p30 and checks the complete decoded output. Unsupported sources, voiceover and codec failures stop safely. Actual Apple device qualification is pending.")}
        .alert("Discard disposable output?",isPresented:$confirmDiscard){Button("Discard",role:.destructive){model.discard()};Button("Keep",role:.cancel){}}
        .alert("Remove the selected clip?",isPresented:$confirmRemove){Button("Remove",role:.destructive){if let id=model.clip?.id{model.edit(.remove(id))}};Button("Keep",role:.cancel){}} message:{Text("The original remains in this project. Undo can restore the clip.")}
        .alert("CUT stopped safely",isPresented:Binding(get:{model.issue != nil},set:{if !$0{model.issue=nil}})){
            Button("OK"){model.issue=nil}
        } message:{Text(model.issue ?? "")}
    }
    private var header:some View{
        HStack{
            VStack(alignment:.leading,spacing:4){
                Text("CUT").font(.system(size:34,weight:.bold)).tracking(4)
                Text("NATIVE PREVIEW").font(.caption2.weight(.semibold)).tracking(1.8).foregroundStyle(gold)
            }
            Spacer()
            Text(model.state?.title ?? "Private workspace").font(.subheadline.weight(.semibold)).lineLimit(1)
            Button("Projects"){if !disabled{model.refresh();showProjects=true}}.buttonStyle(.bordered).disabled(disabled)
        }.foregroundStyle(.white)
    }
    private var controls:some View{
        LazyVGrid(columns:[GridItem(.adaptive(minimum:105),spacing:6)],spacing:6){
            Button{if model.state == nil{showCreate=true}else{importVideo=true;importing=true}}label:{Label("Video",systemImage:"plus")}
                .buttonStyle(DeskButtonStyle()).disabled(disabled || model.state?.imported==true)
            Button{importVideo=false;importing=true}label:{Label("Open .g6",systemImage:"folder")}
                .buttonStyle(DeskButtonStyle()).disabled(disabled)
            Button{model.pack()}label:{Label("Save .g6",systemImage:"tray.and.arrow.up")}
                .buttonStyle(DeskButtonStyle()).disabled(disabled || model.state==nil)
            Button{confirmRender=true}label:{Label("Render",systemImage:"square.and.arrow.up")}
                .buttonStyle(DeskButtonStyle(accent:true)).disabled(disabled || model.clip==nil)
        }
    }
    private func label(_ name:String)->some View{Text(name).font(.caption2.weight(.semibold)).tracking(2).foregroundStyle(gold).frame(maxWidth:.infinity,alignment:.leading)}
    private var monitor:some View{
        VStack(alignment:.leading,spacing:8){
            label("MONITOR")
            ZStack{
                Color.black
                if let player=model.player{MonitorSurface(player:player).accessibilityLabel("Selected original video preview")}
                else{VStack(spacing:8){Image(systemName:"film").font(.system(size:28)).foregroundStyle(grey);Text(model.clip==nil ? "Choose a clip":"Selected original preview").font(.caption).foregroundStyle(grey)}}
            }.aspectRatio(16.0/9.0,contentMode:.fit).overlay(RoundedRectangle(cornerRadius:7).stroke(edge)).clipShape(RoundedRectangle(cornerRadius:7))
            HStack(spacing:6){Button{model.preview()}label:{Label("Play selection",systemImage:"play.fill")}.buttonStyle(DeskButtonStyle()).disabled(disabled || model.clip==nil || model.state?.missing.contains(model.clip?.assetId ?? "")==true)
                Button{model.stopPreview()}label:{Label("Stop",systemImage:"stop.fill")}.buttonStyle(DeskButtonStyle())}
            Text("Original-media preview. Exact cuts are verified only through native export; preview seeking may differ.").font(.caption2).foregroundStyle(grey)
        }
    }
    private var editing:some View{
        VStack(alignment:.leading,spacing:10){
            HStack{label("TIMELINE");Text(timecode(model.totalSeconds)).font(.caption.monospacedDigit()).foregroundStyle(grey)}
            let clips=model.state?.document.clips ?? []
            if clips.isEmpty{Text("Add a qualified video to start constructing your cut.").font(.subheadline).foregroundStyle(grey).padding(18).frame(maxWidth:.infinity,alignment:.leading).background(panel)}
            else{
                ScrollView(.horizontal,showsIndicators:true){HStack(spacing:5){
                    ForEach(clips){c in
                        Button{model.select(c.id)}label:{
                            VStack(alignment:.leading,spacing:6){Text(model.state?.label(c.assetId) ?? "Original").font(.subheadline.bold()).lineLimit(1)
                                Text(timecode(c.end.seconds-c.start.seconds)).font(.caption2.monospacedDigit())
                                Text(model.state?.missing.contains(c.assetId)==true ? "MISSING":(c.muted ? "MUTED":"VIDEO")).font(.system(size:9,weight:.semibold)).foregroundStyle(model.state?.missing.contains(c.assetId)==true ? warm:gold)
                            }.padding(9).frame(width:CGFloat(min(225,max(126,110+(c.end.seconds-c.start.seconds)*12))),height:77,alignment:.leading)
                                .background(c.id==model.selected ? Color(red:0.26,green:0.23,blue:0.18):panel)
                                .overlay(RoundedRectangle(cornerRadius:6).stroke(c.id==model.selected ? gold:edge))
                                .clipShape(RoundedRectangle(cornerRadius:6)).foregroundStyle(.white)
                        }.buttonStyle(.plain).accessibilityAddTraits(c.id==model.selected ? [.isSelected]:[])
                    }
                }.padding(.bottom,5)}
            }
            HStack{Button("Undo"){model.edit(.undo)}.buttonStyle(DeskButtonStyle()).disabled(disabled || model.state==nil);Button("Redo"){model.edit(.redo)}.buttonStyle(DeskButtonStyle()).disabled(disabled || model.state==nil)}
            label("INSPECTOR")
            if let c=model.clip{
                Text(model.state?.label(c.assetId) ?? "Original").font(.headline)
                Text("Source "+timecode(c.start.seconds)+" → "+timecode(c.end.seconds)).font(.caption.monospacedDigit()).foregroundStyle(grey)
                HStack{Button("Trim"){splitFrame=false;showFrame=true}.buttonStyle(DeskButtonStyle()).disabled(disabled || model.selectedFrameBounds==nil)
                    Button("Split"){splitFrame=true;showFrame=true}.buttonStyle(DeskButtonStyle()).disabled(disabled || (model.selectedFrameBounds.map{$0.1-$0.0<=1} ?? true))}
                HStack{Button("← Earlier"){if let i=model.selectedIndex,i>0{model.edit(.reorder(c.id,i-1))}}.buttonStyle(DeskButtonStyle()).disabled(disabled || (model.selectedIndex ?? 0)<=0)
                    Button("Later →"){if let i=model.selectedIndex{model.edit(.reorder(c.id,i+1))}}.buttonStyle(DeskButtonStyle()).disabled(disabled || (model.selectedIndex ?? 0)>=clips.count-1)}
                HStack{Button(c.muted ? "Unmute":"Mute"){model.edit(.audio(c.id,!c.muted,c.gainMilliDb))}.buttonStyle(DeskButtonStyle()).disabled(disabled || model.source?.audio==nil)
                    Button("Gain"){showGain=true}.buttonStyle(DeskButtonStyle()).disabled(disabled || model.source?.audio==nil)}
                Button("Remove selected clip"){confirmRemove=true}.buttonStyle(DeskButtonStyle()).disabled(disabled)
            }else{Text("No clip selected.").font(.subheadline).foregroundStyle(grey)}
            Text("Native preview • local 720p30 SDR AVC, at most one 48 kHz AAC track. 120 seconds / 64 clips per render. Imported projects retain their portable edits even if native rendering is unavailable. No voiceover render yet.").font(.caption).foregroundStyle(grey).padding(.top,6)
        }.foregroundStyle(.white)
    }
    private var statusBar:some View{
        VStack(alignment:.leading,spacing:6){
            if model.busy{ProgressView().tint(gold);Button("Cancel work"){model.cancelWork()}.buttonStyle(DeskButtonStyle())}
            if let pending=model.pending{
                HStack{Button{model.save()}label:{Text("Save verified "+(pending.video ? "MP4":"project"))}.buttonStyle(DeskButtonStyle(accent:true)).disabled(disabled)
                    Button("Discard"){confirmDiscard=true}.buttonStyle(DeskButtonStyle()).disabled(disabled)}
            }
            if !model.ready && !model.busy{Button("Retry opening workspace"){model.start()}.buttonStyle(DeskButtonStyle())}
            Text(model.status).font(.caption).foregroundStyle(grey)
        }
    }
    private var projects:some View{
        NavigationStack{List{
            Button{showProjects=false;showCreate=true}label:{Label("New private project",systemImage:"plus.circle")}.disabled(model.busy)
            ForEach(model.projects){p in Button{showProjects=false;model.open(p.id)}label:{
                HStack{VStack(alignment:.leading){Text(p.title);Text(p.imported ? "Portable import":"Local workspace").font(.caption).foregroundStyle(.secondary)};Spacer();if p.id==model.state?.id{Image(systemName:"checkmark.circle.fill").foregroundStyle(gold)}}
            }.disabled(model.busy)}
        }.navigationTitle("Private projects").toolbar{ToolbarItem(placement:.confirmationAction){Button("Done"){showProjects=false}}}}.preferredColorScheme(.dark)
    }
}

@main struct CutApp:App{
    @StateObject private var model=DeskModel()
    var body:some Scene{WindowGroup{DeskView(model:model)}}
}
