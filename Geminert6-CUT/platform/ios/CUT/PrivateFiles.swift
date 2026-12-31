import Foundation
import Darwin
import CryptoKit

enum PrivateFiles {
    static let assetLimit: Int64 = 256 << 20
    static let packageLimit: Int64 = 512 << 20
    private static let reserve: Int64 = 128 << 20
    static func root() throws -> URL {
        let fm=FileManager.default
        let base=try fm.url(for:.applicationSupportDirectory,in:.userDomainMask,appropriateFor:nil,create:true).resolvingSymlinksInPath()
        var root=base.appendingPathComponent("CUT",isDirectory:true)
        if !fm.fileExists(atPath:root.path) {try fm.createDirectory(at:root,withIntermediateDirectories:false,attributes:[.posixPermissions:0o700,.protectionKey:FileProtectionType.completeUntilFirstUserAuthentication])}
        let values=try root.resourceValues(forKeys:[.isDirectoryKey,.isSymbolicLinkKey])
        try require(values.isDirectory==true && values.isSymbolicLink != true,"Private app directory unavailable.")
        try fm.setAttributes([.posixPermissions:0o700],ofItemAtPath:root.path)
        var exclude=URLResourceValues();exclude.isExcludedFromBackup=true
        try root.setResourceValues(exclude)
        return root
    }
    static func available(_ url:URL, bytes:Int64) throws {
        let info=try url.resourceValues(forKeys:[.volumeAvailableCapacityKey])
        guard let capacity=info.volumeAvailableCapacity else {throw CutFailure("Private disk capacity could not be confirmed.")}
        try require(Int64(capacity)>=bytes+reserve,"Not enough private storage for a safe copy or render.")
    }
    static func selectedURL(_ url:URL, to stage:URL, limit:Int64, cancel:Cancellation) throws {
        // The only external read is from the URL delivered by UIDocumentPicker.
        let granted=url.startAccessingSecurityScopedResource()
        defer {if granted{url.stopAccessingSecurityScopedResource()}}
        let coordinator=NSFileCoordinator(filePresenter:nil)
        var coordinationError:NSError?;var actionError:Error?
        coordinator.coordinate(readingItemAt:url,options:.withoutChanges,error:&coordinationError){coordinated in
            do {try copyIntoExisting(coordinated,stage,limit:limit,cancel:cancel)}
            catch {actionError=error}
        }
        if let e=coordinationError{throw e}
        if let e=actionError{throw e}
    }
    static func copyIntoExisting(_ source:URL,_ destination:URL,limit:Int64,cancel:Cancellation)throws {
        try cancel.check()
        let src=source.path.withCString{Darwin.open($0,O_RDONLY|O_NOFOLLOW|O_CLOEXEC|O_NONBLOCK)}
        guard src>=0 else{throw CutFailure("The selected document cannot be read as a regular file.")}
        defer{Darwin.close(src)}
        var first=stat()
        try require(fstat(src,&first)==0 && first.st_mode&S_IFMT==S_IFREG && first.st_size>0 && first.st_size<=limit,"Select one bounded, ordinary local file.")
        try available(destination.deletingLastPathComponent(),bytes:Int64(first.st_size))
        let dst=destination.path.withCString{Darwin.open($0,O_WRONLY|O_NOFOLLOW|O_CLOEXEC)}
        guard dst>=0 else{throw CutFailure("Private staging file unavailable.")}
        defer{Darwin.close(dst)}
        var staged=stat()
        try require(fstat(dst,&staged)==0 && staged.st_mode&S_IFMT==S_IFREG && staged.st_size==0 && staged.st_nlink==1,"Private stage is not a fresh ordinary file.")
        var buffer=[UInt8](repeating:0,count:128*1024);var total:Int64=0
        while true {
            try cancel.check()
            let count=buffer.withUnsafeMutableBytes{Darwin.read(src,$0.baseAddress,$0.count)}
            if count<0 && errno==EINTR{continue}
            try require(count>=0,"Provider read failed.")
            if count==0{break}
            total+=Int64(count)
            try require(total<=first.st_size && total<=limit,"Selected document changed or exceeded its size limit.")
            var pos=0
            while pos<count {
                let n=buffer.withUnsafeBytes{Darwin.write(dst,$0.baseAddress!.advanced(by:pos),count-pos)}
                if n<0 && errno==EINTR{continue}
                try require(n>0,"Private staging write failed.");pos+=n
            }
        }
        var after=stat()
        try require(fstat(src,&after)==0 && total==first.st_size &&
          first.st_dev==after.st_dev && first.st_ino==after.st_ino && first.st_size==after.st_size &&
          first.st_mtimespec.tv_sec==after.st_mtimespec.tv_sec && first.st_mtimespec.tv_nsec==after.st_mtimespec.tv_nsec &&
          first.st_ctimespec.tv_sec==after.st_ctimespec.tv_sec && first.st_ctimespec.tv_nsec==after.st_ctimespec.tv_nsec,
          "Selected original changed during import.")
        try require(fsync(dst)==0,"Private stage could not be synced.")
    }
    static func makeWork(_ root:URL) throws -> URL {
        try available(root,bytes:256<<20)
        let url=root.appendingPathComponent("work-"+UUID().uuidString.lowercased(),isDirectory:true)
        try FileManager.default.createDirectory(at:url,withIntermediateDirectories:false,attributes:[.posixPermissions:0o700,.protectionKey:FileProtectionType.completeUntilFirstUserAuthentication])
        return url
    }
    static func disposeWork(_ url:URL) {
        // Only a directory created by the current operation under the private
        // root. No user/provider path ever enters this function.
        guard url.lastPathComponent.hasPrefix("work-"), UUID(uuidString:String(url.lastPathComponent.dropFirst(5))) != nil else{return}
        try? FileManager.default.removeItem(at:url)
    }
    static func sweepWork(_ root:URL) throws {
        let list=try FileManager.default.contentsOfDirectory(at:root,includingPropertiesForKeys:[.isDirectoryKey,.isSymbolicLinkKey],options:[.skipsHiddenFiles])
        try require(list.count<2_000,"Private cleanup directory limit.")
        for item in list where item.lastPathComponent.hasPrefix("work-") {
            guard UUID(uuidString:String(item.lastPathComponent.dropFirst(5))) != nil else{continue}
            let info=try item.resourceValues(forKeys:[.isDirectoryKey,.isSymbolicLinkKey]);if info.isDirectory==true && info.isSymbolicLink != true{disposeWork(item)}
        }
    }
    static func digest(_ url:URL,limit:Int64,cancel:Cancellation)throws ->String {
        let fd=url.path.withCString{Darwin.open($0,O_RDONLY|O_NOFOLLOW|O_CLOEXEC|O_NONBLOCK)}
        guard fd>=0 else{throw CutFailure("Selected file unavailable for readback.")}
        defer{Darwin.close(fd)}
        var first=stat();try require(fstat(fd,&first)==0 && first.st_mode&S_IFMT==S_IFREG && first.st_size>0 && first.st_size<=limit,"Invalid readback file.")
        var hash=SHA256(), bytes=[UInt8](repeating:0,count:128*1024),total:Int64=0
        while true {
            try cancel.check();let n=bytes.withUnsafeMutableBytes{Darwin.read(fd,$0.baseAddress,$0.count)}
            if n<0 && errno==EINTR{continue};try require(n>=0,"Readback stopped.");if n==0{break}
            total+=Int64(n);try require(total<=limit && total<=first.st_size,"Readback size changed.")
            hash.update(data:Data(bytes.prefix(n)))
        }
        var after=stat();try require(total==first.st_size && fstat(fd,&after)==0 && first.st_dev==after.st_dev && first.st_ino==after.st_ino && first.st_size==after.st_size && first.st_mtimespec.tv_sec==after.st_mtimespec.tv_sec && first.st_mtimespec.tv_nsec==after.st_mtimespec.tv_nsec && first.st_ctimespec.tv_sec==after.st_ctimespec.tv_sec && first.st_ctimespec.tv_nsec==after.st_ctimespec.tv_nsec,"File changed during readback.")
        return hash.finalize().map{String(format:"%02x",$0)}.joined()
    }
    static func exportCopy(_ pending:PendingOutput,root:URL,cancel:Cancellation)throws -> (URL,URL) {
        let work=try makeWork(root);let original=URL(fileURLWithPath:pending.path)
        let target=work.appendingPathComponent(pending.filename)
        do{
            let created=FileManager.default.createFile(atPath:target.path,contents:nil,attributes:[.posixPermissions:0o600])
            try require(created,"Unable to create disposable picker file.")
            try copyIntoExisting(original,target,limit:packageLimit,cancel:cancel)
            let hash=try digest(target,limit:packageLimit,cancel:cancel)
            try require(hash==pending.digest,"Disposable file changed.")
            return (work,target)
        }catch{disposeWork(work);throw error}
    }
}
