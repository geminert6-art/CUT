package org.geminert6.cut;

import android.content.ContentResolver;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.os.CancellationSignal;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructStat;
import android.util.AtomicFile;
import cutnative.HighPairProject;
import org.json.JSONObject;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.util.concurrent.atomic.AtomicBoolean;

/** Durable private pending result; no document URI, external filename or grant is recorded. QA app only. */
final class PairEditorFiles {
    private PairEditorFiles(){}
    static final long OUT_LIMIT=16L<<20;
    static IOException bad(){return new IOException("Private result or selection changed; no destination was opened.");}
    static void need(boolean ok)throws IOException{if(!ok)throw bad();}
    static AtomicFile receipt(File store)throws IOException{
        File f=new File(store,"paired-editor-output.json");need(f.equals(f.getCanonicalFile()));return new AtomicFile(f);
    }
    static JSONObject read(File store)throws Exception{
        AtomicFile a=receipt(store);File base=a.getBaseFile();
        // A lone .new is an interrupted *first* write, not an AtomicFile commit.
        // Never read, adopt, or interpret its bytes as a pending result. The
        // next startWrite may replace it; the abandoned generated MP4 is not
        // removed here without a committed receipt identifying it.
        if(!base.exists()&&!new File(base+".bak").exists())return null;
        try(InputStream stream=a.openRead();ByteArrayOutputStream b=new ByteArrayOutputStream()){
            byte[] v=new byte[1024];for(int n;(n=stream.read(v))!=-1;){need(n>0&&b.size()+n<=3072);b.write(v,0,n);}
            return new JSONObject(new String(b.toByteArray(),StandardCharsets.UTF_8));
        }
    }
    static final String UUID="[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}";
    static File file(File root,JSONObject j)throws Exception{
        String d=j.getString("dir");need(d.matches("cut-pair-private-[A-Za-z0-9_-]{1,80}"));
        File dir=new File(root,d),f=new File(dir,"result.mp4");
        need(root.equals(root.getCanonicalFile())&&dir.equals(dir.getCanonicalFile())&&f.equals(f.getCanonicalFile()));
        StructStat s=Os.lstat(dir.getPath());need(OsConstants.S_ISDIR(s.st_mode)&&s.st_uid==android.os.Process.myUid()&&(s.st_mode&077)==0);
        return f;
    }
    static File verifyBytes(File root,JSONObject j,AtomicBoolean stop)throws Exception{
        need(j.length()==11&&j.getInt("v")==1&&j.getString("id").matches(UUID)&&j.getString("rev").matches(UUID)&&j.getString("src").matches("[a-f0-9]{64}")
                &&j.getLong("first")>=0&&j.getLong("end")<=HighPairNative.MAX&&j.getLong("frames")==j.getLong("end")-j.getLong("first")
                &&j.getLong("frames")>=1&&j.getLong("samples")==1600*j.getLong("frames")&&j.getString("sha").matches("[a-f0-9]{64}"));
        File f=file(root,j);
        try(HighProfileVideoRenderer.OwnedFd opened=HighProfileVideoRenderer.OwnedFd.open(root,f,false)){
            need(opened.initial.st_size==j.getLong("bytes")&&opened.initial.st_size>0&&opened.initial.st_size<=OUT_LIMIT);
            need(j.getString("sha").equals(HighPairNative.hash(f,stop)));HighPairNative.stillNamesFile(opened,f);
        }return f;
    }
    static File verify(File root,HighPairProject p,JSONObject j,AtomicBoolean stop)throws Exception{
        JSONObject s=new JSONObject(p.state());
        need(j.getString("id").equals(s.getString("id"))&&j.getString("rev").equals(s.getString("revision"))&&j.getString("src").equals(s.getString("originalSha"))
                &&j.getLong("first")==s.getLong("first")&&j.getLong("end")==s.getLong("end")&&j.getLong("frames")==s.getLong("outputFrames")&&j.getLong("samples")==s.getLong("outputSamples"));
        p.files(j.getString("rev"));return verifyBytes(root,j,stop);
    }
    // Same-process, one-shot instrumentation of the actual commit boundary.
    // Only this disposable QA source set defines it; no Intent, provider,
    // preference or external caller accesses it. Never skips any proof.
    static final AtomicBoolean STOP_AT_COMMITTED_BOUNDARY_FOR_QA=new AtomicBoolean();
    static JSONObject describe(HighPairProject p,HighPairNative.Output o)throws Exception {
        JSONObject s=new JSONObject(p.state());
        return new JSONObject().put("v",1).put("dir",o.file.getParentFile().getName()).put("id",s.getString("id")).put("src",s.getString("originalSha"))
            .put("rev",o.revision).put("first",s.getLong("first")).put("end",s.getLong("end")).put("frames",o.frames)
            .put("samples",o.samples).put("sha",o.sha).put("bytes",o.file.length());
    }
    static JSONObject keep(File root,File store,HighPairProject p,HighPairNative.Output o,AtomicBoolean stop)throws Exception{
        JSONObject j=describe(p,o);
        need(verify(root,p,j,stop).equals(o.file)&&read(store)==null);AtomicFile a=receipt(store);
        FileOutputStream out=a.startWrite();try{out.write(j.toString().getBytes(StandardCharsets.UTF_8));NativeMedia.check(stop);a.finishWrite(out);out=null;}finally{if(out!=null)a.failWrite(out);}
        if(HighProfileQaBuild.PAIRED_EDITOR_QA&&STOP_AT_COMMITTED_BOUNDARY_FOR_QA.getAndSet(false))stop.set(true);
        // Cancellation after finishWrite cannot undo an atomic commit. Finish
        // the bounded readback without the job's cancel flag. Closing the Activity
        // doesn't interrupt this single serialized worker either.
        JSONObject reopened=read(store);need(reopened!=null&&reopened.toString().equals(j.toString()));
        verify(root,p,reopened,new AtomicBoolean(false));return reopened;
    }
    static void removeGenerated(File root,File file)throws Exception{
        JSONObject locator=new JSONObject().put("dir",file.getParentFile().getName());need(file.equals(file(root,locator)));
        try(HighProfileVideoRenderer.OwnedFd owned=HighProfileVideoRenderer.OwnedFd.open(root,file,false)){
            HighPairNative.stillNamesFile(owned,file);Files.delete(file.toPath());
        }Files.delete(file.getParentFile().toPath());
    }
    static String copySelected(ContentResolver cr,Uri uri,File stage,AtomicBoolean stop,CancellationSignal signal)throws Exception{
        MessageDigest digest=MessageDigest.getInstance("SHA-256");long count=0;
        try(ParcelFileDescriptor selected=cr.openFileDescriptor(uri,"r",signal)){
            if(selected==null)throw new IOException("The selected file is unavailable.");StructStat before=Os.fstat(selected.getFileDescriptor());
            if(!OsConstants.S_ISREG(before.st_mode)||before.st_size<=0||before.st_size>HighPairNative.LIMIT||Os.lseek(selected.getFileDescriptor(),0,OsConstants.SEEK_SET)!=0)
                throw new IOException("Choose a locally available, nonempty, seekable MP4 of at most 96 MiB.");
            try(InputStream in=new ParcelFileDescriptor.AutoCloseInputStream(ParcelFileDescriptor.dup(selected.getFileDescriptor()));FileOutputStream out=new FileOutputStream(stage)){
                byte[] b=new byte[131072];for(int n;(n=in.read(b))!=-1;){NativeMedia.check(stop);if(n==0)continue;
                    if(n>before.st_size-count||stage.getUsableSpace()<HighPairNative.RESERVE)throw new IOException("The source changed or private storage is insufficient.");
                    out.write(b,0,n);digest.update(b,0,n);count+=n;}
                StructStat after=Os.fstat(selected.getFileDescriptor());
                if(count!=before.st_size||after.st_size!=count||before.st_mtim.tv_sec!=after.st_mtim.tv_sec||before.st_mtim.tv_nsec!=after.st_mtim.tv_nsec)
                    throw new IOException("The selected source changed during copying. Please retry with a stable local MP4.");
                out.getFD().sync();
            }
        }
        StringBuilder h=new StringBuilder();for(byte b:digest.digest())h.append(Character.forDigit((b&255)>>>4,16)).append(Character.forDigit(b&15,16));
        return h.toString();
    }
    // Deliberately support only local seekable, new empty destinations. Do NOT open with "w"/"wt",
    // which can truncate an original before its identity, size or descriptor can be verified.
    static void copyVerified(ContentResolver cr,Uri destination,File root,HighPairProject p,JSONObject j,AtomicBoolean stop,CancellationSignal signal)throws Exception{
        File f=verify(root,p,j,stop);if(!"content".equals(destination.getScheme()))throw bad();
        try(ParcelFileDescriptor before=cr.openFileDescriptor(destination,"r",signal)){
            if(before==null)throw new IOException("The destination cannot be opened for verification.");StructStat b=Os.fstat(before.getFileDescriptor());
            if(!OsConstants.S_ISREG(b.st_mode)||b.st_size!=0)throw new IOException("Choose a new, empty file. Nothing was overwritten.");
        }NativeMedia.check(stop);
        try(HighProfileVideoRenderer.OwnedFd original=HighProfileVideoRenderer.OwnedFd.open(root,f,false);ParcelFileDescriptor fd=cr.openFileDescriptor(destination,"rw",signal)){
            if(fd==null)throw new IOException("The destination cannot be opened.");StructStat dst=Os.fstat(fd.getFileDescriptor());
            if(!OsConstants.S_ISREG(dst.st_mode)||dst.st_size!=0||Os.lseek(fd.getFileDescriptor(),0,OsConstants.SEEK_SET)!=0)throw new IOException("Choose a new, empty local file. Nothing was overwritten.");
            try(FileInputStream source=new FileInputStream(f);ParcelFileDescriptor duplicate=ParcelFileDescriptor.dup(fd.getFileDescriptor());
                OutputStream out=new ParcelFileDescriptor.AutoCloseOutputStream(duplicate)){
                byte[] b=new byte[131072];long count=0;for(int n;(n=source.read(b))!=-1;){NativeMedia.check(stop);if(n==0)continue;need(n<=j.getLong("bytes")-count);out.write(b,0,n);count+=n;}
                if(count!=j.getLong("bytes"))throw bad();out.flush();Os.fsync(fd.getFileDescriptor());
            }HighPairNative.stillNamesFile(original,f);
        }
        try(ParcelFileDescriptor readback=cr.openFileDescriptor(destination,"r",signal)){
            need(readback!=null);StructStat b=Os.fstat(readback.getFileDescriptor());
            need(OsConstants.S_ISREG(b.st_mode)&&b.st_size==j.getLong("bytes")&&Os.lseek(readback.getFileDescriptor(),0,OsConstants.SEEK_SET)==0);
            String seen=HighProfilePendingReceipt.digest(new ParcelFileDescriptor.AutoCloseInputStream(ParcelFileDescriptor.dup(readback.getFileDescriptor())),b.st_size,stop);
            need(seen.equals(j.getString("sha")));verify(root,p,j,stop);}
        catch(Exception e){throw new IOException("Destination read-back did not match. The private result is retained; create another new file.",e);}
    }
}
