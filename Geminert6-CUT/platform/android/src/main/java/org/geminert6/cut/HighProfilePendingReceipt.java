package org.geminert6.cut;

import android.os.Process;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructStat;
import android.util.AtomicFile;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.concurrent.atomic.AtomicBoolean;

/** A private, atomic receipt for precisely one already verified, immutable render.
 * Never a capability certificate, external URI, or permission to overwrite a file. */
final class HighProfilePendingReceipt {
    private static final String NAME="verified-output.json";
    private static final long MAX_RECEIPT=8192;
    private static final String UUID="[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}";
    final String name, sha, project, asset, sourceSha, revision, sourceRevision, decoder, encoder;
    final HighProfileCodecs.Lane lane;
    final long bytes, first, end, fps, sourceFrames;
    final int width,height,bitrate;

    private HighProfilePendingReceipt(JSONObject j) throws Exception {
        String[] keys={"version","name","sha","project","asset","sourceSha","revision","sourceRevision","lane","bytes",
                "first","end","fps","sourceFrames","width","height","bitrate","decoder","encoder"};
        if(j.length()!=keys.length||j.getInt("version")!=1)throw bad();
        for(String k:keys)if(!j.has(k)||j.isNull(k))throw bad();
        name=j.getString("name");sha=j.getString("sha");project=j.getString("project");asset=j.getString("asset");
        sourceSha=j.getString("sourceSha");revision=j.getString("revision");sourceRevision=j.getString("sourceRevision");
        decoder=j.getString("decoder");encoder=j.getString("encoder");
        lane=HighProfileCodecs.Lane.valueOf(j.getString("lane"));bytes=j.getLong("bytes");
        first=j.getLong("first");end=j.getLong("end");fps=j.getLong("fps");sourceFrames=j.getLong("sourceFrames");
        width=j.getInt("width");height=j.getInt("height");bitrate=j.getInt("bitrate");
        if(!name.matches("cut-high-video-[A-Za-z0-9-]+\\.mp4")||!sha.matches("[0-9a-f]{64}")
                ||!sourceSha.matches("[0-9a-f]{64}")||!project.matches(UUID)||!asset.matches(UUID)
                ||!revision.matches(UUID)||!sourceRevision.matches(UUID)||!codecName(decoder)||!codecName(encoder)
                ||bytes<1||bytes>HighProfileVideoRenderer.MAX_BYTES||bitrate<1
                ||!HighProfileClock.nativeGeometry(width,height))throw bad();
        HighProfileClock.Rate rate=new HighProfileClock.Rate(fps,1);
        HighProfileVideoRenderer.validateRange(rate,sourceFrames,first,end,bytes);
        if(lane==HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR&&(!HighProfileCodecs.supportedSoftwareProfile(width,height,rate)||sourceFrames>96||bytes>(96L<<20)))throw bad();
    }

    static HighProfilePendingReceipt create(JSONObject state,File output,String sha,HighProfileCodecs.Lane lane,
                                             String decoder,String encoder,int bitrate)throws Exception {
        return new HighProfilePendingReceipt(new JSONObject().put("version",1).put("name",output.getName()).put("sha",sha)
                .put("project",state.getString("id")).put("asset",state.getString("asset")).put("sourceSha",state.getString("sha256"))
                .put("revision",state.getString("revision")).put("sourceRevision",state.getString("sourceRevision"))
                .put("lane",lane.name()).put("bytes",output.length()).put("first",state.getLong("first")).put("end",state.getLong("end"))
                .put("fps",state.getLong("fps")).put("sourceFrames",state.getLong("frames")).put("width",state.getInt("width"))
                .put("height",state.getInt("height")).put("bitrate",bitrate).put("decoder",decoder).put("encoder",encoder));
    }
    private static boolean codecName(String s){return s.matches("[A-Za-z0-9._-]{1,160}");}
    private static IOException bad(){return new IOException("Private verified output receipt is invalid; no file was replaced.");}
    boolean binds(JSONObject s,HighProfileCodecs.Lane expected)throws Exception {
        return lane==expected&&project.equals(s.getString("id"))&&asset.equals(s.getString("asset"))
                &&sourceSha.equals(s.getString("sha256"))&&revision.equals(s.getString("revision"))
                &&sourceRevision.equals(s.getString("sourceRevision"))&&first==s.getLong("first")&&end==s.getLong("end")
                &&fps==s.getLong("fps")&&sourceFrames==s.getLong("frames")&&width==s.getInt("width")&&height==s.getInt("height");
    }
    private JSONObject json()throws Exception {
        return new JSONObject().put("version",1).put("name",name).put("sha",sha).put("project",project).put("asset",asset)
                .put("sourceSha",sourceSha).put("revision",revision).put("sourceRevision",sourceRevision).put("lane",lane.name())
                .put("bytes",bytes).put("first",first).put("end",end).put("fps",fps).put("sourceFrames",sourceFrames)
                .put("width",width).put("height",height).put("bitrate",bitrate).put("decoder",decoder).put("encoder",encoder);
    }
    File file(File privateRoot)throws Exception {
        File root=privateRoot.getCanonicalFile();File f=new File(root,name);
        if(!f.equals(f.getCanonicalFile())||!root.equals(f.getParentFile()))throw bad();
        StructStat st=Os.lstat(f.getPath());
        if(!OsConstants.S_ISREG(st.st_mode)||st.st_uid!=Process.myUid()||st.st_nlink!=1||st.st_size!=bytes)throw bad();
        return f;
    }
    File verify(File privateRoot,AtomicBoolean stop)throws Exception {
        File f=file(privateRoot);
        if(!sha.equals(digest(new FileInputStream(f),bytes,stop)))throw bad();
        file(privateRoot);return f;
    }
    private static AtomicFile receipt(File storeRoot)throws IOException {
        File root=storeRoot.getCanonicalFile();File f=new File(root,NAME);
        if(!root.isDirectory()||!f.equals(f.getCanonicalFile()))throw bad();
        return new AtomicFile(f);
    }
    private static boolean exists(AtomicFile a){
        File base=a.getBaseFile();return base.exists()||new File(base.getPath()+".bak").exists()||new File(base.getPath()+".new").exists();
    }
    static boolean hasReceipt(File storeRoot)throws Exception{return exists(receipt(storeRoot));}
    static HighProfilePendingReceipt read(File storeRoot)throws Exception {
        AtomicFile a=receipt(storeRoot);
        if(!exists(a))return null;
        try(FileInputStream in=a.openRead()){
            ByteArrayOutputStream b=new ByteArrayOutputStream();
            byte[] block=new byte[4096];for(int n;(n=in.read(block))!=-1;){if(n>MAX_RECEIPT-b.size())throw bad();if(n>0)b.write(block,0,n);}
            return new HighProfilePendingReceipt(new JSONObject(new String(b.toByteArray(),StandardCharsets.UTF_8)));
        }
    }
    void persist(File storeRoot)throws Exception {
        AtomicFile a=receipt(storeRoot);if(exists(a))throw new IOException("A verified private result is already pending.");
        byte[] data=json().toString().getBytes(StandardCharsets.UTF_8);if(data.length>MAX_RECEIPT)throw bad();
        FileOutputStream out=null;
        try{out=a.startWrite();out.write(data);a.finishWrite(out);out=null;}
        finally{if(out!=null)a.failWrite(out);}
        HighProfilePendingReceipt actual=read(storeRoot);
        if(actual==null||!actual.json().toString().equals(json().toString()))throw bad();
    }
    static void clear(File storeRoot)throws Exception {
        AtomicFile a=receipt(storeRoot);a.delete();if(exists(a))throw new IOException("Could not clear private verified receipt.");
    }
    static String digest(java.io.InputStream stream,long expected,AtomicBoolean stop)throws Exception {
        if(stream==null||expected<1||expected>HighProfileVideoRenderer.MAX_BYTES)throw bad();
        try(java.io.InputStream in=stream){
            MessageDigest hash=MessageDigest.getInstance("SHA-256");long count=0;byte[] b=new byte[131072];
            for(int n;(n=in.read(b))!=-1;){if(stop==null||stop.get()||Thread.currentThread().isInterrupted())throw new IOException("Cancelled");
                if(n==0)continue;if(n>expected-count)throw bad();hash.update(b,0,n);count+=n;}
            if(count!=expected)throw bad();StringBuilder s=new StringBuilder();
            for(byte v:hash.digest())s.append(String.format(java.util.Locale.ROOT,"%02x",v&255));return s.toString();
        }
    }
}
