package org.geminert6.cut;

import android.content.*;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.content.pm.ProviderInfo;
import android.net.Uri;
import android.provider.DocumentsContract;
import android.os.*;
import android.system.*;
import android.util.AtomicFile;
import android.util.Base64;
import cutnative.*;
import org.json.JSONObject;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

/** Private, revision-bound typed grading for the dedicated QA activity. */
final class LookEditorStore {
    static final String AREA=HighProfileQaBuild.COLOR_PILOT?"CUT-color-pilot-private":HighProfileQaBuild.PAIRED_CUBE3D_EDITOR_QA?"CUT-cube3d-editor-software-qa":"CUT-look-editor-software-qa",
        PREFS=HighProfileQaBuild.COLOR_PILOT?"CUT-color-pilot-index":HighProfileQaBuild.PAIRED_CUBE3D_EDITOR_QA?"CUT-cube3d-editor-index":"CUT-look-editor-index",ID=PairEditorFiles.UUID;
    private static final int JSON_CAP=LookEditorRecipe.JSON_LIMIT;
    // All instances share one private state lock, including same-process reopen/test clients.
    private static final Object STATE_LOCK=new Object();
    final Context context;final File root,area;final HighPairStore store;
    LookEditorStore(Context c)throws Exception{
        need(HighProfileQaBuild.PAIRED_LOOK_EDITOR_QA||HighProfileQaBuild.COLOR_PILOT);HighProfileCodecs.requireSoftwareGuest(1280,720,new HighProfileClock.Rate(30,1));context=c;
        root=c.getNoBackupFilesDir().getCanonicalFile();area=new File(root,AREA);store=Cutnative.openHighPairStore(area.getPath());
    }
    private static IOException bad(){return new IOException("Grade or paired source changed; no destination was opened.");}
    static void need(boolean value)throws IOException{if(!value)throw bad();}
    private AtomicFile file(String leaf)throws IOException{
        File f=new File(area,leaf);need(f.equals(f.getCanonicalFile())&&area.equals(area.getCanonicalFile()));return new AtomicFile(f);
    }
    private JSONObject read(String leaf)throws Exception{
        AtomicFile f=file(leaf);File b=f.getBaseFile();
        if(!b.exists()&&!new File(b+".bak").exists())return null;
        try(InputStream in=f.openRead();ByteArrayOutputStream out=new ByteArrayOutputStream()){
            byte[] a=new byte[4096];for(int n;(n=in.read(a))!=-1;){need(n>0&&n<=JSON_CAP-out.size());out.write(a,0,n);}
            return new JSONObject(new String(out.toByteArray(),StandardCharsets.UTF_8));
        }
    }
    private void commit(String leaf,JSONObject doc,AtomicBoolean stop)throws Exception{
        byte[] data=doc.toString().getBytes(StandardCharsets.UTF_8);need(data.length<=JSON_CAP);
        AtomicFile f=file(leaf);FileOutputStream o=f.startWrite();
        try{o.write(data);NativeMedia.check(stop);f.finishWrite(o);o=null;}finally{if(o!=null)f.failWrite(o);}
        JSONObject written=read(leaf);need(written!=null&&doc.toString().equals(written.toString()));
    }
    HighPairProject current()throws Exception{
        String id=context.getSharedPreferences(PREFS,0).getString("current",null);if(id==null)return null;
        need(id.matches(ID));HighPairProject p=store.open(id);state(p);return p;
    }
    static JSONObject state(HighPairProject p)throws Exception{
        JSONObject s=new JSONObject(p.state());need(s.getLong("frames")==96&&s.getLong("first")==8&&s.getLong("end")==48&&s.getLong("outputFrames")==40&&s.getLong("outputSamples")==64000);
        p.files(s.getString("revision"));return s;
    }
    /** The pilot accepts only an explicitly returned local document grant from
     * the platform Files/Downloads providers, not arbitrary content providers,
     * tree URIs, persistable grants, or synthetic QA authorities. The provider
     * still must offer the same stable regular seekable descriptor below. */
    private void requirePilotDocument(Uri uri,boolean write)throws IOException{
        if(!HighProfileQaBuild.COLOR_PILOT)return;
        if(uri==null||!"content".equals(uri.getScheme())||uri.getFragment()!=null||uri.getQuery()!=null||DocumentsContract.isTreeUri(uri)
            ||!DocumentsContract.isDocumentUri(context,uri))
            throw new IOException("Color Pilot needs an authorized local Files or Downloads document.");
        String authority=uri.getAuthority();
        if(!"com.android.externalstorage.documents".equals(authority)&&!"com.android.providers.downloads.documents".equals(authority))
            throw new IOException("Only local Android Files and Downloads document providers are supported in this pilot.");
        ProviderInfo provider=context.getPackageManager().resolveContentProvider(authority,0);
        if(provider==null||provider.applicationInfo==null||!provider.enabled||!provider.applicationInfo.enabled
                ||(provider.applicationInfo.flags&(ApplicationInfo.FLAG_SYSTEM|ApplicationInfo.FLAG_UPDATED_SYSTEM_APP))==0)
            throw new IOException("Local platform document provider could not be verified.");
        int access=Intent.FLAG_GRANT_READ_URI_PERMISSION|(write?Intent.FLAG_GRANT_WRITE_URI_PERMISSION:0);
        if(context.checkUriPermission(uri,android.os.Process.myPid(),android.os.Process.myUid(),access)!=PackageManager.PERMISSION_GRANTED)
            throw new IOException("Choose the file again in Android Files to authorize this operation.");
    }
    HighPairProject importSource(Uri uri,AtomicBoolean stop,CancellationSignal sig)throws Exception{
        requirePilotDocument(uri,false);
        need(current()==null&&read("grade.json")==null&&receipt()==null);
        HighPairStage stage=store.makeStage();try{
            need("content".equals(uri.getScheme()));
            File incoming=new File(stage.originalPath());
            String sha=PairEditorFiles.copySelected(context.getContentResolver(),uri,incoming,stop,sig);
            String decoder=HighProfileCodecs.softwareOnlyCandidates(1280,720,new HighProfileClock.Rate(30,1),false,0).get(0).name;
            // Refuse a different frame range before committing a private paired project.
            HighProfileVideoRenderer.provePairedSoftwareVideoMember(context,incoming,96,decoder,stop);
            HighPairProject p=HighPairNative.importStage(context,stage,sha,stop);JSONObject initial=new JSONObject(p.state());
            need(initial.getLong("frames")==96&&initial.getString("originalSha").equals(sha));
            p.trim(initial.getString("revision"),8,48);JSONObject s=state(p);
            NativeMedia.check(stop);
            // A completed private source becomes selectable through this sole explicit QA index.
            need(context.getSharedPreferences(PREFS,0).edit().putString("current",s.getString("id")).commit());return p;
        }finally{stage.discard();}
    }
    byte[] selectCurve(Uri uri,AtomicBoolean stop,CancellationSignal sig)throws Exception{
        requirePilotDocument(uri,false);
        need("content".equals(uri.getScheme()));ContentResolver cr=context.getContentResolver();
        try(ParcelFileDescriptor fd=cr.openFileDescriptor(uri,"r",sig)){
            need(fd!=null);FileDescriptor d=fd.getFileDescriptor();StructStat before=Os.fstat(d);
            need(OsConstants.S_ISREG(before.st_mode)&&before.st_size>=1&&before.st_size<=LookEditorRecipe.BYTE_LIMIT&&Os.lseek(d,0,OsConstants.SEEK_SET)==0);
            byte[] raw=new byte[(int)before.st_size];
            try(InputStream in=new ParcelFileDescriptor.AutoCloseInputStream(ParcelFileDescriptor.dup(d))){
                int pos=0;while(pos<raw.length){NativeMedia.check(stop);int n=in.read(raw,pos,raw.length-pos);need(n>0);pos+=n;}need(in.read()==-1);
            }
            StructStat after=Os.fstat(d);need(before.st_size==after.st_size&&before.st_mtim.tv_sec==after.st_mtim.tv_sec&&before.st_mtim.tv_nsec==after.st_mtim.tv_nsec
                    &&before.st_ctim.tv_sec==after.st_ctim.tv_sec&&before.st_ctim.tv_nsec==after.st_ctim.tv_nsec);
            LookEditorRecipe.parse(raw);return raw;
        }
    }
    static final class Edit{
        final byte[] raw;final int strength;final String base,nonce,token,curveSha,id;
        final LookEditorRecipe recipe;
        Edit(JSONObject d,JSONObject s)throws Exception{
            need(d.length()==8&&d.getInt("v")==1&&s.getString("id").equals(d.getString("id"))&&s.getString("revision").equals(d.getString("base")));
            base=d.getString("base");id=d.getString("id");nonce=d.getString("nonce");
            Object amount=d.get("strength");need(amount instanceof Integer);strength=(Integer)amount;
            String encoded=d.getString("raw");need(encoded.length()>0&&encoded.length()<=LookEditorRecipe.ENCODED_LIMIT);
            raw=Base64.decode(encoded,Base64.NO_WRAP);need(Base64.encodeToString(raw,Base64.NO_WRAP).equals(encoded));recipe=LookEditorRecipe.parse(raw);
            token=recipe.editableRevision(base,strength,nonce);
            curveSha=recipe.curveSha;
            need(curveSha.equals(d.getString("cubeSha"))&&token.equals(d.getString("token")));
        }
    }
    Edit edit(HighPairProject p)throws Exception{JSONObject e=read("grade.json");return e==null?null:new Edit(e,state(p));}
    Edit apply(HighPairProject p,byte[] lut,int percent,String expected,AtomicBoolean stop)throws Exception{
        synchronized(STATE_LOCK){
        JSONObject s=state(p);Edit previous=edit(p);
        need(previous==null?expected==null:previous.token.equals(expected));
        byte[] bytes=lut.clone();LookEditorRecipe q=LookEditorRecipe.parse(bytes);String nonce=UUID.randomUUID().toString(),base=s.getString("revision");
        JSONObject e=new JSONObject().put("v",1).put("id",s.getString("id")).put("base",base).put("nonce",nonce).put("strength",percent)
            .put("raw",Base64.encodeToString(bytes,Base64.NO_WRAP)).put("cubeSha",q.curveSha).put("token",q.editableRevision(base,percent,nonce));
        commit("grade.json",e,stop);Edit found=edit(p);need(found!=null&&found.token.equals(e.getString("token")));return found;
        }
    }
    /** Playback owns a verified read-only private descriptor, never a
     * caller path, URI, broad grant or mutable rendered copy. */
    static final class ReviewLease implements AutoCloseable {
        final File file;final HighProfileVideoRenderer.OwnedFd owned;final long bytes,frames;
        private boolean closed;
        ReviewLease(File f,HighProfileVideoRenderer.OwnedFd fd,long n){file=f;owned=fd;bytes=fd.initial.st_size;frames=n;}
        FileDescriptor descriptor()throws Exception{check();return owned.fd;}
        void check()throws Exception{need(!closed);HighPairNative.stillNamesFile(owned,file);}
        @Override public void close()throws Exception{
            if(!closed){try{check();}finally{closed=true;owned.close();}}
        }
    }
    ReviewLease openReview(HighPairProject p,String expectedReceipt,AtomicBoolean stop)throws Exception{
        synchronized(STATE_LOCK){
            need(HighProfileQaBuild.COLOR_PILOT&&p!=null);NativeMedia.check(stop);
            JSONObject s=state(p);HighPairProject persisted=current();
            need(persisted!=null);JSONObject current=state(persisted);
            need(s.getString("id").equals(current.getString("id"))&&s.getString("revision").equals(current.getString("revision")));
            File f;long bound,exact=-1,frames;String expected;
            if(expectedReceipt==null){
                JSONObject paths=new JSONObject(p.files(s.getString("revision")));
                f=new File(paths.getString("Original"));bound=HighPairNative.LIMIT;expected=s.getString("originalSha");frames=s.getLong("frames");
            }else{
                JSONObject r=receipt();need(r!=null&&expectedReceipt.equals(r.toString()));
                f=verify(p,r,stop);JSONObject pair=pair(r);bound=PairEditorFiles.OUT_LIMIT;exact=pair.getLong("bytes");expected=pair.getString("sha");frames=pair.getLong("frames");
            }
            HighProfileVideoRenderer.OwnedFd held=HighProfileVideoRenderer.OwnedFd.open(root,f,false);
            boolean keep=false;
            try{
                long size=held.initial.st_size;need(size>=1&&size<=bound&&(exact<0||exact==size));
                need(Os.lseek(held.fd,0,OsConstants.SEEK_SET)==0);
                String digest=HighProfilePendingReceipt.digest(new ParcelFileDescriptor.AutoCloseInputStream(ParcelFileDescriptor.dup(held.fd)),size,stop);
                need(expected.equals(digest)&&Os.lseek(held.fd,0,OsConstants.SEEK_SET)==0);
                HighPairNative.stillNamesFile(held,f);
                need(s.getString("revision").equals(state(p).getString("revision")));
                if(expectedReceipt!=null){JSONObject r=receipt();need(r!=null&&expectedReceipt.equals(r.toString())&&verify(p,r,stop).equals(f));}
                NativeMedia.check(stop);HighPairNative.stillNamesFile(held,f);
                keep=true;return new ReviewLease(f,held,frames);
            }finally{if(!keep)held.close();}
        }
    }
    JSONObject receipt()throws Exception{return read("look-result.json");}
    static JSONObject pair(JSONObject r)throws Exception{
        need(r!=null&&r.length()==4&&r.getInt("v")==1&&r.getString("token").matches("[0-9a-f]{64}")
                &&r.getString("cubeSha").matches("[0-9a-f]{64}"));return r.getJSONObject("pair");
    }
    File verify(HighPairProject p,JSONObject r,AtomicBoolean stop)throws Exception{
        Edit e=edit(p);need(e!=null&&e.token.equals(r.getString("token"))&&e.curveSha.equals(r.getString("cubeSha")));
        return PairEditorFiles.verify(root,p,pair(r),stop);
    }
    JSONObject render(HighPairProject p,String token,AtomicBoolean stop)throws Exception{
        synchronized(STATE_LOCK){
        Edit e=edit(p);need(e!=null&&token.equals(e.token)&&receipt()==null);
        LookEditorRecipe.Result output=null;
        try{
            output=e.recipe.renderEditable(context,p,e.base,e.strength,e.nonce,stop);
            need(token.equals(output.recipeRevision)&&e.curveSha.equals(output.curveSha));
            JSONObject r=new JSONObject().put("v",1).put("token",token).put("cubeSha",e.curveSha).put("pair",PairEditorFiles.describe(p,output.media));
            need(verify(p,r,stop).equals(output.media.file)&&receipt()==null);
            commit("look-result.json",r,stop);
            JSONObject saved=receipt();need(verify(p,saved,new AtomicBoolean(false)).equals(output.media.file));return saved;
        }catch(Exception problem){
            // Never unlink media named by any durable result, including interrupted postcommit checks.
            JSONObject saved=receipt();
            if(saved!=null){verify(p,saved,new AtomicBoolean(false));return saved;}
            if(output!=null)PairEditorFiles.removeGenerated(root,output.media.file);throw problem;
        }
        }
    }
    void publish(HighPairProject p,JSONObject r,Uri dst,AtomicBoolean stop,CancellationSignal sig)throws Exception{
        synchronized(STATE_LOCK){
        requirePilotDocument(dst,true);
        JSONObject saved=receipt();need(saved!=null&&saved.toString().equals(r.toString()));verify(p,saved,stop);
        PairEditorFiles.copyVerified(context.getContentResolver(),dst,root,p,pair(r),stop,sig);
        verify(p,saved,stop);clear(saved);
        }
    }
    void discard(JSONObject r,AtomicBoolean stop)throws Exception{
        synchronized(STATE_LOCK){
        JSONObject saved=receipt();need(saved!=null&&saved.toString().equals(r.toString()));PairEditorFiles.verifyBytes(root,pair(saved),stop);clear(saved);
        }
    }
    private void clear(JSONObject r)throws Exception{
        File f=PairEditorFiles.file(root,pair(r));file("look-result.json").delete();
        need(receipt()==null);PairEditorFiles.removeGenerated(root,f);
    }
}
