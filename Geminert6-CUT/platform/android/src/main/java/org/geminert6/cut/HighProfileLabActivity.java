package org.geminert6.cut;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.OpenableColumns;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.text.InputType;
import cutnative.Cutnative;
import cutnative.HighStore;
import cutnative.HighProject;
import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.security.MessageDigest;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;

/** Separate high-profile laboratory. A metadata/capability match is never a
 * feature certification. Only a just-completed native render plus independent
 * verification can produce a private result for user-authorized export. */
public final class HighProfileLabActivity extends Activity {
    private static final int OPEN = 401, SAVE = 402;
    private static final ExecutorService WORK = Executors.newSingleThreadExecutor();
    private static final int BG=0xff101114, TEXT=0xffeeeff0, MUTED=0xffadb1ba;
    private final Handler main=new Handler(Looper.getMainLooper());
    private final AtomicBoolean stop=new AtomicBoolean();
    private HighStore store;
    private HighProject project;
    private JSONObject state;
    private boolean busy, dead;
    private TextView status, selection;
    private EditText first, end, mbps;
    private Button open, choose, trim, render, cancel, save, discard;
    private String pendingPath, pendingSha, pendingLabel;
    interface Task<T>{T work()throws Exception;}
    interface Done<T>{void display(T value)throws Exception;}

    @Override public void onCreate(Bundle b) {
        super.onCreate(b);
        build();
        if(Build.VERSION.SDK_INT<29){status.setText("API 29+ is required to distinguish hardware codecs. This lab is disabled on your device.");return;}
        job("Opening separate private V2 projects",()->{
            store=Cutnative.openHighStore(new File(getNoBackupFilesDir(),"CUT-high-v2").getCanonicalPath());
            pendingPath=getPreferences(MODE_PRIVATE).getString("pending_path",null);
            pendingSha=getPreferences(MODE_PRIVATE).getString("pending_sha",null);
            pendingLabel=getPreferences(MODE_PRIVATE).getString("pending_label",null);
            String id=getPreferences(MODE_PRIVATE).getString("project","");
            if(!id.isEmpty()){project=store.open(id);return new JSONObject(project.state());}
            return null;
        }, s->{state=s;refresh();say("Choose a local video. Hardware execution, not advertisement, is required.");});
    }
    @Override protected void onStop(){super.onStop();if(busy)stop.set(true);}
    @Override protected void onDestroy(){dead=true;stop.set(true);main.removeCallbacksAndMessages(null);super.onDestroy();}

    private int dp(int v){return Math.round(v*getResources().getDisplayMetrics().density);}
    private TextView text(String s,int size,int color){TextView t=new TextView(this);t.setText(s);t.setTextSize(size);t.setTextColor(color);t.setPadding(0,dp(6),0,dp(6));return t;}
    private Button button(String label,Runnable click){Button b=new Button(this);b.setText(label);b.setAllCaps(false);b.setOnClickListener(v->click.run());b.setMinHeight(dp(48));return b;}
    private EditText integer(String label){EditText e=new EditText(this);e.setSingleLine(true);e.setHint(label);e.setTextColor(TEXT);e.setHintTextColor(MUTED);e.setInputType(InputType.TYPE_CLASS_NUMBER);e.setContentDescription(label);return e;}
    private void build(){
        ScrollView sc=new ScrollView(this);sc.setFillViewport(true);sc.setBackgroundColor(BG);
        LinearLayout col=new LinearLayout(this);col.setOrientation(LinearLayout.VERTICAL);col.setPadding(dp(20),dp(20),dp(20),dp(24));sc.addView(col);
        if(Build.VERSION.SDK_INT>=30)sc.setOnApplyWindowInsetsListener((v,insets)->{android.graphics.Insets bars=insets.getInsets(android.view.WindowInsets.Type.systemBars()|android.view.WindowInsets.Type.displayCutout());col.setPadding(dp(20)+bars.left,dp(20)+bars.top,dp(20)+bars.right,dp(24)+bars.bottom);return insets;});
        getWindow().setStatusBarColor(BG);getWindow().setNavigationBarColor(BG);
        col.addView(text("CUT / HIGH PROFILE LAB",23,TEXT));
        col.addView(text("Experimental • one video-only clip at original size and rate. No sound removal, scaling, captions or platform certification. Unsupported hardware or any evidence discrepancy stops the operation.",14,MUTED));
        status=text("Preparing private workspace",14,TEXT);status.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);col.addView(status);
        open=button("Choose authorized local video",this::pick);col.addView(open);
        choose=button("Open a previous lab project",this::projects);col.addView(choose);
        selection=text("No admitted video",16,TEXT);col.addView(selection);
        col.addView(text("First frame (inclusive)",13,MUTED));first=integer("First frame");col.addView(first);
        col.addView(text("End frame (exclusive)",13,MUTED));end=integer("Exclusive end frame");col.addView(end);
        trim=button("Save exact frame selection",this::trim);col.addView(trim);
        col.addView(text("Encoder target bitrate (Mbps)",13,MUTED));mbps=integer("Target Mbps");mbps.setText("12");col.addView(mbps);
        render=button("Attempt native render & independent verification",this::render);col.addView(render);
        cancel=button("Cancel current operation",()->{stop.set(true);say("Cancelling at the next checked boundary…");});col.addView(cancel);
        save=button("Save a verified private result",this::save);col.addView(save);
        discard=button("Discard a verified private result",this::discard);col.addView(discard);
        col.addView(button("Return to regular CUT",()->{if(!busy)finish();else say("Cancel or wait before leaving.");}));
        setContentView(sc);refresh();
    }
    private void say(String s){status.setText(s);}
    private void tick(String s){main.post(()->{if(!dead&&busy)say(s);});}
    private void refresh(){
        boolean ready=store!=null&&!busy, has=state!=null;
        open.setEnabled(ready);choose.setEnabled(ready);trim.setEnabled(ready&&has);
        first.setEnabled(ready&&has);end.setEnabled(ready&&has);mbps.setEnabled(ready&&has);
        render.setEnabled(ready&&has&&pendingPath==null);cancel.setEnabled(busy);
        save.setEnabled(ready&&pendingPath!=null);discard.setEnabled(ready&&pendingPath!=null);
        if(pendingPath!=null)save.setText("Save verified result: "+(pendingLabel==null?"earlier selection":pendingLabel));
        else save.setText("Save a verified private result");
        if(has){
            selection.setText(state.optString("title")+"\n"+state.optInt("width")+" × "+state.optInt("height")+" / "+state.optLong("fps")+" fps  •  "+state.optLong("frames")+" source frames\nSource decoder proof exists; each render is independently verified.");
            first.setText(Long.toString(state.optLong("first")));end.setText(Long.toString(state.optLong("end")));
        } else selection.setText("No admitted video");
    }
    private <T> void job(String label,Task<T> task,Done<T> done){
        if(busy||dead)return;busy=true;stop.set(false);refresh();say(label);
        WORK.execute(()->{
            try{
                T result=task.work();
                main.post(()->{if(dead)return;busy=false;try{done.display(result);}catch(Exception e){say("Operation stopped: "+e.getMessage());}refresh();});
            }catch(Exception e){
                String message=e.getMessage();main.post(()->{if(dead)return;busy=false;refresh();say("Operation stopped: "+(message==null?e.getClass().getSimpleName():message));});
            }
        });
    }
    private void check()throws IOException{if(stop.get()||Thread.currentThread().isInterrupted())throw new IOException("Cancelled");}
    private void pick(){
        if(busy||store==null)return;
        Intent i=new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("video/*")
                .putExtra(Intent.EXTRA_LOCAL_ONLY,true).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        try{startActivityForResult(i,OPEN);}catch(Exception e){say("Android local file picker unavailable.");}
    }
    private void projects(){
        job("Reading private projects",()->new JSONArray(store.list()),list->{
            String[] titles=new String[list.length()];for(int i=0;i<titles.length;i++)titles[i]=list.getJSONObject(i).getString("title");
            if(titles.length==0){say("No lab projects. Use the local video picker.");return;}
            new AlertDialog.Builder(this).setTitle("Separate V2 projects").setItems(titles,(d,n)->{
                String id=list.optJSONObject(n).optString("id");job("Opening verified project",()->{
                    HighProject p=store.open(id);JSONObject st=new JSONObject(p.state());p.original(st.getString("revision"));
                    if(!getPreferences(MODE_PRIVATE).edit().putString("project",id).commit())throw new IOException("Could not save current project selection");
                    project=p;return st;
                },st->{state=st;say("Reopened private source and exact saved selection.");refresh();});
            }).setNegativeButton("Close",null).show();
        });
    }
    private String name(Uri uri){
        try(Cursor c=getContentResolver().query(uri,new String[]{OpenableColumns.DISPLAY_NAME},null,null,null)){if(c!=null&&c.moveToFirst()&&c.getString(0)!=null)return c.getString(0);}
        catch(Exception ignored){}
        return "Selected local video";
    }
    private String copyImport(Uri uri,File stage)throws Exception{
        MessageDigest hash=MessageDigest.getInstance("SHA-256");long count=0;
        try(InputStream in=getContentResolver().openInputStream(uri);FileOutputStream out=new FileOutputStream(stage)){
            if(in==null)throw new IOException("The selected file is unavailable");
            byte[] block=new byte[131072];
            for(int n;(n=in.read(block))!=-1;){check();if(n==0)continue;
                if(n>HighProfileVideoRenderer.MAX_BYTES-count||stage.getUsableSpace()<(128L<<20))throw new IOException("Private staging size/space limit");
                out.write(block,0,n);hash.update(block,0,n);count+=n;
            }
            if(count<1)throw new IOException("Empty video");
            out.getFD().sync();
        }
        return hex(hash.digest());
    }
    private void importVideo(Uri uri){
        job("Copying the document you selected into private storage",()->{
            String stage=store.makeImportStage();
            try{
                File f=new File(stage);
                String digest=copyImport(uri,f);
                HighProfileVideoRenderer.ProposedSource profile=HighProfileVideoRenderer.inspectAuthorized(this,f,stop);
                String decoder=HighProfileCodecs.candidates(profile.width,profile.height,profile.rate,false,0,false).get(0).name;
                tick("Proving actual source frames with "+decoder);
                HighProfileVideoRenderer.proveAuthorizedSource(this,f,profile,decoder,stop);
                check();
                String id=store.importVideo(stage,name(uri),profile.width,profile.height,profile.rate.num,profile.frames,digest);
                HighProject p=store.open(id);JSONObject st=new JSONObject(p.state());
                if(!getPreferences(MODE_PRIVATE).edit().putString("project",id).commit())throw new IOException("Project saved, but current-project pointer could not be saved. Reopen it in Projects.");
                project=p;return st;
            }finally{store.removeImportStage(stage);}
        },st->{state=st;mbps.setText(st.getInt("width")*st.getInt("height")>=3840*2160?"40":"12");say("All source frames decoded and verified; exact V2 selection saved.");refresh();});
    }
    private void trim(){
        if(state==null||project==null)return;
        try{
            long a=Long.parseLong(first.getText().toString()),b=Long.parseLong(end.getText().toString());
            if(a<0||a>=b||b>state.getLong("frames"))throw new IOException("Use valid half-open source frame bounds");
            String revision=state.getString("revision");HighProject p=project;
            job("Saving exact frame selection",()->new JSONObject(p.trim(revision,a,b)),st->{state=st;say("Selection saved and bound to the exact source revision.");refresh();});
        }catch(Exception e){say("Use valid first and exclusive end frame values.");}
    }
    private void render(){
        if(state==null||project==null||pendingPath!=null)return;
        try{
            long rateMbps=Long.parseLong(mbps.getText().toString());if(rateMbps<1||rateMbps>320)throw new IOException("Choose 1–320 Mbps; the actual codec range must also admit it");
            final int bitrate=(int)(rateMbps*1_000_000);
            JSONObject st=new JSONObject(state.toString());HighProject p=project;
            if(Long.parseLong(first.getText().toString())!=st.getLong("first")||Long.parseLong(end.getText().toString())!=st.getLong("end")){
                say("Save your modified selection first.");return;
            }
            job("Revalidating exact private source and codec candidates",()->{
                String rev=st.getString("revision");File source=new File(p.original(rev));
                int w=st.getInt("width"),h=st.getInt("height");
                HighProfileClock.Rate rate=new HighProfileClock.Rate(st.getLong("fps"),1);
                long frames=st.getLong("frames"),a=st.getLong("first"),b=st.getLong("end");
                long seconds=(rate.boundaryUs(b-a)+999_999)/1_000_000;
                long estimate=seconds*bitrate/8;
                long limit=Math.max(16L<<20,estimate+estimate/3+(16L<<20));
                if(limit>HighProfileVideoRenderer.MAX_BYTES)throw new IOException("Chosen bitrate and length exceed the private output bound");
                String decoder=HighProfileCodecs.candidates(w,h,rate,false,0,false).get(0).name;
                String encoder=HighProfileCodecs.candidates(w,h,rate,true,bitrate,false).get(0).name;
                tick("Attempting "+encoder+" with "+decoder+". No alternate codec will be substituted.");
                File output=HighProfileVideoRenderer.render(this,source,w,h,rate,frames,a,b,bitrate,limit,decoder,encoder,stop);
                boolean keep=false;
                try{
                    if(!rev.equals(new JSONObject(p.state()).getString("revision")))throw new IOException("Selection changed during rendering");
                    String digest=digest(new FileInputStream(output));check();
                    String label=st.getString("title")+" ["+a+", "+b+")";
                    if(!getPreferences(MODE_PRIVATE).edit().putString("pending_path",output.getPath()).putString("pending_sha",digest).putString("pending_label",label).commit())throw new IOException("Could not retain verified output receipt");
                    pendingPath=output.getPath();pendingSha=digest;pendingLabel=label;keep=true;
                    return true;
                }finally{if(!keep)output.delete();}
            },ok->say("Native encode and independent decode passed for this single result. Save to a location you choose."));
        }catch(Exception e){say("Check frame bounds and target bitrate.");}
    }
    private static String hex(byte[] hash){StringBuilder s=new StringBuilder();for(byte b:hash)s.append(String.format(java.util.Locale.ROOT,"%02x",b&255));return s.toString();}
    private String digest(InputStream stream)throws Exception{
        if(stream==null)throw new IOException("Read-back unavailable");
        try(InputStream in=stream){
            MessageDigest hash=MessageDigest.getInstance("SHA-256");long count=0;byte[] b=new byte[131072];
            for(int n;(n=in.read(b))!=-1;){check();if(n==0)continue;if(n>HighProfileVideoRenderer.MAX_BYTES-count)throw new IOException("Read-back exceeds limit");hash.update(b,0,n);count+=n;}
            if(count<1)throw new IOException("Empty output");
            return hex(hash.digest());
        }
    }
    private File pendingFile()throws IOException{
        if(pendingPath==null||pendingSha==null||!pendingSha.matches("[0-9a-f]{64}"))throw new IOException("No verified private result receipt");
        File f=new File(pendingPath);
        if(!f.equals(f.getCanonicalFile())||!f.getParentFile().equals(getNoBackupFilesDir().getCanonicalFile())
                ||!f.getName().matches("cut-high-video-[A-Za-z0-9-]+\\.mp4")||!f.isFile())throw new IOException("Private result unavailable");
        return f;
    }
    private void save(){
        if(pendingPath==null||busy)return;
        Intent i=new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("video/mp4")
                .putExtra(Intent.EXTRA_TITLE,"CUT-high-profile.mp4").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION|Intent.FLAG_GRANT_WRITE_URI_PERMISSION);
        try{startActivityForResult(i,SAVE);}catch(Exception e){say("Android save picker unavailable.");}
    }
    private void clearPending()throws IOException{
        if(!getPreferences(MODE_PRIVATE).edit().remove("pending_path").remove("pending_sha").remove("pending_label").commit())
            throw new IOException("Could not update the private result receipt");
        pendingPath=null;pendingSha=null;pendingLabel=null;
    }
    private void copyOutput(Uri uri){
        job("Copying only the verified result to your selected destination",()->{
            File f=pendingFile();String expected=pendingSha;
            if(!expected.equals(digest(new FileInputStream(f))))throw new IOException("Private verified bytes changed");
            try(InputStream in=new FileInputStream(f);OutputStream out=getContentResolver().openOutputStream(uri,"w")){
                if(out==null)throw new IOException("Output destination unavailable");
                byte[] b=new byte[131072];for(int n;(n=in.read(b))!=-1;){check();if(n>0)out.write(b,0,n);}out.flush();
            }
            if(!expected.equals(digest(getContentResolver().openInputStream(uri))))throw new IOException("Destination did not match; private verified result retained");
            clearPending();if(!f.delete())throw new IOException("Saved verified copy; private temporary file requires cleanup");
            return true;
        },ok->say("Saved and verified destination read-back."));
    }
    private void discard(){
        new AlertDialog.Builder(this).setTitle("Discard private verified result?").setMessage("The authorized original and V2 selection stay unchanged. Only this disposable render copy is removed.").setPositiveButton("Discard",(d,n)->job("Discarding private render copy",()->{File f=null;try{f=pendingFile();}catch(IOException missing){/* Forget only the stale receipt, never an arbitrary file. */}clearPending();if(f!=null&&!f.delete())throw new IOException("Temporary copy requires cleanup");return true;},ok->say("Rendered copy discarded."))).setNegativeButton("Keep",null).show();
    }
    @Override protected void onActivityResult(int request,int result,Intent data){
        super.onActivityResult(request,result,data);
        if(result!=RESULT_OK||data==null||data.getData()==null)return;
        Uri uri=data.getData();
        if(!"content".equals(uri.getScheme())){say("Choose a document through Android's local file picker.");return;}
        if(request==OPEN)importVideo(uri);else if(request==SAVE)copyOutput(uri);
    }
}
