package org.geminert6.cut;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.database.Cursor;
import android.graphics.Typeface;
import android.media.MediaPlayer;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.OpenableColumns;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.SeekBar;
import android.widget.TextView;
import android.widget.VideoView;
import android.text.InputType;
import android.text.Editable;
import android.text.TextWatcher;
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
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;

/** Visible experimental one-clip editor. Production remains named hardware-only.
 * The explicit software QA lane is compiled out of ordinary app builds. */
public final class HighProfileLabActivity extends Activity {
    static final String QA_EXTRA="org.geminert6.cut.qa.SOFTWARE_EDITOR";
    private static final int OPEN=401,SAVE=402;
    private static final ExecutorService WORK=Executors.newSingleThreadExecutor();
    private static final int BG=0xff101114,PANEL=0xff191b1f,TEXT=0xffeeeff0,MUTED=0xffadb1ba,ACCENT=0xffd7c09a;
    private static final long PILOT_MAX_FRAMES=3600, PILOT_MAX_INPUT=2L<<30, PILOT_MAX_OUTPUT=2L<<30;
    private static final long QA_MAX_FRAMES=96, QA_MAX_BYTES=96L<<20;
    private final Handler main=new Handler(Looper.getMainLooper());
    private final AtomicBoolean stop=new AtomicBoolean();
    private HighProfileCodecs.Lane lane=HighProfileCodecs.Lane.HARDWARE_ONLY;
    private File storeRoot;
    private HighStore store;
    private HighProject project;
    private JSONObject state;
    private HighProfilePendingReceipt pending;
    private boolean busy,dead,writingControls,receiptProblem,legacyReceipt;
    private String pairLabel="";
    private TextView status,selection,clock,capability,previewNote;
    private EditText first,end,mbps;
    private SeekBar firstBar,endBar;
    private Button open,choose,trim,probe,render,cancel,save,discard,play,stopPlay,firstMinus,firstPlus,endMinus,endPlus;
    private VideoView player;
    private MediaPlayer playing;
    private long previewEndMs;
    private boolean isPlaying;
    private int previewGeneration;
    interface Task<T>{T work()throws Exception;}
    interface Done<T>{void display(T value)throws Exception;}

    @Override public void onCreate(Bundle b) {
        super.onCreate(b);
        boolean qaRequested=getIntent()!=null&&getIntent().getBooleanExtra(QA_EXTRA,false);
        if(qaRequested&&HighProfileQaBuild.SOFTWARE_EDITOR_QA) {
            try{HighProfileCodecs.requireSoftwareGuest(1280,720,new HighProfileClock.Rate(30,1));lane=HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR;}
            catch(IOException refusal){build();say("Software-only QA editor is unavailable on this device.");return;}
        }else if(qaRequested){build();say("Software-only QA editor is not included in this build.");return;}
        build();
        if(Build.VERSION.SDK_INT<29){say("Android 10 / API 29+ is required to distinguish hardware codecs.");return;}
        job("Opening private experimental projects",()->{
            storeRoot=new File(getNoBackupFilesDir(),qa()?"CUT-high-v2-software-ui-qa":"CUT-high-v2").getCanonicalFile();
            store=Cutnative.openHighStore(storeRoot.getPath());
            // An older receipt has no revision/codec binding. Preserve it, never claim it qualifies.
            legacyReceipt=!qa()&&getPreferences(MODE_PRIVATE).contains("pending_path");
            HighProfilePendingReceipt saved=HighProfilePendingReceipt.read(storeRoot);
            String id=saved!=null?saved.project:getPreferences(MODE_PRIVATE).getString(prefKey(),"");
            if(id.isEmpty())return null;
            HighProject p=store.open(id);JSONObject st=new JSONObject(p.state());
            requirePilot(st);p.original(st.getString("revision"));
            if(saved!=null){
                if(!saved.binds(st,lane))throw new IOException("Private pending result no longer matches its exact project selection. It was retained.");
                saved.verify(getNoBackupFilesDir(),stop);pending=saved;
            }
            project=p;return st;
        },s->{state=s;pairLabel=pending==null?"":pair(pending.decoder,pending.encoder);syncControls();
            say(pending!=null?"Recovered verified private output. Save a copy or discard it."
                    :legacyReceipt?"Older private output retained; this editor will not certify or overwrite it."
                    :s==null?"Choose a local silent 720p30 MP4.":"Reopened the exact saved selection. Recheck codec candidates before rendering.");});
    }
    @Override public void onConfigurationChanged(android.content.res.Configuration config){super.onConfigurationChanged(config);stopPreview();}
    @Override protected void onStop(){super.onStop();stopPreview();if(busy)stop.set(true);}
    @Override protected void onDestroy(){dead=true;stopPreview();stop.set(true);main.removeCallbacksAndMessages(null);super.onDestroy();}
    private boolean qa(){return lane==HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR;}
    private String prefKey(){return qa()?"qa_software_editor_project":"project";}
    private int dp(float v){return Math.round(v*getResources().getDisplayMetrics().density);}
    private TextView text(String s,int size,int color){TextView t=new TextView(this);t.setText(s);t.setTextSize(size);t.setTextColor(color);t.setPadding(0,dp(5),0,dp(5));return t;}
    private Button button(String label,String tag,Runnable click){Button b=new Button(this);b.setText(label);b.setAllCaps(false);b.setMinHeight(dp(48));b.setTag(tag);b.setOnClickListener(v->click.run());return b;}
    private EditText integer(String label,String tag){EditText e=new EditText(this);e.setSingleLine(true);e.setHint(label);e.setTextColor(TEXT);e.setHintTextColor(MUTED);e.setInputType(InputType.TYPE_CLASS_NUMBER);e.setContentDescription(label);e.setTag(tag);return e;}
    private LinearLayout row(LinearLayout parent,View... views){LinearLayout r=new LinearLayout(this);r.setOrientation(LinearLayout.HORIZONTAL);r.setGravity(Gravity.CENTER_VERTICAL);for(View v:views)r.addView(v,new LinearLayout.LayoutParams(0,-2,1));parent.addView(r);return r;}
    private void build(){
        ScrollView sc=new ScrollView(this);sc.setFillViewport(true);sc.setBackgroundColor(BG);
        LinearLayout col=new LinearLayout(this);col.setOrientation(LinearLayout.VERTICAL);col.setPadding(dp(20),dp(20),dp(20),dp(24));sc.addView(col);
        if(Build.VERSION.SDK_INT>=30)sc.setOnApplyWindowInsetsListener((v,insets)->{android.graphics.Insets bars=insets.getInsets(WindowInsets.Type.systemBars()|WindowInsets.Type.displayCutout());col.setPadding(dp(20)+bars.left,dp(20)+bars.top,dp(20)+bars.right,dp(24)+bars.bottom);return insets;});
        getWindow().setStatusBarColor(BG);getWindow().setNavigationBarColor(BG);
        TextView brand=text("CUT / EXPERIMENTAL EDITOR",23,TEXT);brand.setTypeface(null,Typeface.BOLD);col.addView(brand);
        col.addView(text(qa()?"SOFTWARE ONLY • Disposable emulator QA, not hardware certification."
                :"HARDWARE ONLY • Experimental profile: one silent 1280 × 720, 30 fps AVC/SDR clip, up to 120 seconds. Named codecs and actual complete verification required. No audio removal or implicit fallback.",14,ACCENT));
        status=text("Preparing private workspace",14,TEXT);status.setTag("editor-status");status.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);col.addView(status);
        open=button("Open local video","editor-open",this::pick);choose=button("Private projects","editor-projects",this::projects);row(col,open,choose);
        FrameLayout monitor=new FrameLayout(this);monitor.setBackgroundColor(0xff000000);
        int height=Math.max(120,Math.min(236,(getResources().getConfiguration().screenWidthDp-40)*9/16));col.addView(monitor,new LinearLayout.LayoutParams(-1,dp(height)));
        player=new VideoView(this);player.setContentDescription("Private original video preview (approximate seek)");monitor.addView(player,new FrameLayout.LayoutParams(-1,-1,Gravity.CENTER));
        previewNote=text("Original-media preview • approximate seek, not render evidence",12,MUTED);previewNote.setTag("editor-preview-note");col.addView(previewNote);
        play=button("▶ Preview selection","editor-play",this::preview);stopPlay=button("■ Stop","editor-stop",this::stopPreview);row(col,play,stopPlay);
        selection=text("No admitted video",16,TEXT);selection.setTag("editor-selection");col.addView(selection);
        TextView header=text("SOURCE TRIM  /  EXACT FRAME BOUNDS",12,ACCENT);header.setTypeface(null,Typeface.BOLD);col.addView(header);
        clock=text("Select a local video to set an in/out range.",14,MUTED);clock.setTag("editor-clock");col.addView(clock);
        first=integer("First inclusive frame","editor-first");end=integer("Exclusive end frame","editor-end");
        firstMinus=button("−1 in","editor-in-minus",()->step(true,-1));firstPlus=button("+1 in","editor-in-plus",()->step(true,1));
        endMinus=button("−1 out","editor-out-minus",()->step(false,-1));endPlus=button("+1 out","editor-out-plus",()->step(false,1));
        col.addView(text("IN • inclusive",13,MUTED));row(col,firstMinus,first,firstPlus);
        firstBar=new SeekBar(this);firstBar.setContentDescription("First inclusive source frame");firstBar.setTag("editor-first-bar");col.addView(firstBar);
        col.addView(text("OUT • exclusive",13,MUTED));row(col,endMinus,end,endPlus);
        endBar=new SeekBar(this);endBar.setContentDescription("Exclusive source end frame");endBar.setTag("editor-end-bar");col.addView(endBar);
        trim=button("Apply exact trim","editor-trim",this::trim);col.addView(trim);
        TextWatcher watcher=new TextWatcher(){public void beforeTextChanged(CharSequence x,int a,int c,int n){}
            public void onTextChanged(CharSequence x,int a,int before,int count){if(!writingControls)editChanged();}
            public void afterTextChanged(Editable e){}};
        first.addTextChangedListener(watcher);end.addTextChangedListener(watcher);
        firstBar.setOnSeekBarChangeListener(bar(true));endBar.setOnSeekBarChangeListener(bar(false));
        capability=text("No exact codec pair checked. Advertisement is not execution.",13,MUTED);capability.setTag("editor-capability");col.addView(capability);
        col.addView(text("Encoder target Mbps • exact named codec must admit bitrate",13,MUTED));
        mbps=integer("Target Mbps","editor-bitrate");mbps.setText("8");col.addView(mbps);
        probe=button("Check named codec pair","editor-probe",this::checkPair);col.addView(probe);
        render=button("Render & verify a new MP4","editor-render",this::render);col.addView(render);
        cancel=button("Cancel current operation","editor-cancel",()->{stop.set(true);say("Cancelling at the next checked boundary…");});col.addView(cancel);
        save=button("Save verified copy…","editor-save",this::save);discard=button("Discard private output","editor-discard",this::discard);row(col,save,discard);
        col.addView(button("Return to regular CUT","editor-back",()->{if(!busy)finish();else say("Cancel or wait for the current operation.");}));
        setContentView(sc);refresh();
    }
    private void say(String s){status.setText(s);}
    private void tick(String s){main.post(()->{if(!dead&&busy)say(s);});}
    private boolean editable(){return store!=null&&!busy&&state!=null&&pending==null&&!receiptProblem;}
    private long[] bounds(){
        if(state==null)return null;
        try{long a=Long.parseLong(first.getText().toString()),b=Long.parseLong(end.getText().toString());
            return a>=0&&b>a&&b<=state.getLong("frames")?new long[]{a,b}:null;
        }catch(Exception e){return null;}
    }
    private boolean dirty(){long[] x=bounds();return state!=null&&(x==null||x[0]!=state.optLong("first")||x[1]!=state.optLong("end"));}
    private void refresh(){
        boolean ready=store!=null&&!busy&&!receiptProblem,has=state!=null,edit=editable(),saved=has&&!dirty();
        open.setEnabled(ready&&pending==null);choose.setEnabled(ready&&pending==null);
        first.setEnabled(edit);end.setEnabled(edit);firstBar.setEnabled(edit);endBar.setEnabled(edit);
        firstMinus.setEnabled(edit);firstPlus.setEnabled(edit);endMinus.setEnabled(edit);endPlus.setEnabled(edit);
        trim.setEnabled(edit&&bounds()!=null&&dirty());mbps.setEnabled(edit);probe.setEnabled(edit&&saved);
        render.setEnabled(edit&&saved);cancel.setEnabled(busy);
        play.setEnabled(ready&&has&&saved);stopPlay.setEnabled(isPlaying||playing!=null);
        save.setEnabled(ready&&pending!=null);discard.setEnabled(ready&&pending!=null);
        if(has)selection.setText(state.optString("title")+"\n"+state.optInt("width")+" × "+state.optInt("height")+" / "+state.optLong("fps")+" fps   •   "+state.optLong("frames")+" source frames");
        else selection.setText("No admitted video");
        if(pending!=null)capability.setText("Verified private result • "+(pending.end-pending.first)+" output frames • "+pair(pending.decoder,pending.encoder));
        else capability.setText(pairLabel.isEmpty()?"No exact named pair currently checked.":pairLabel+" • advertised, not render proof");
        updateClock();
    }
    private void syncControls(){
        writingControls=true;
        try{
            if(state!=null){int n=(int)state.optLong("frames"),a=(int)state.optLong("first"),b=(int)state.optLong("end");
                firstBar.setMax(n);endBar.setMax(n);firstBar.setProgress(a);endBar.setProgress(b);first.setText(Integer.toString(a));end.setText(Integer.toString(b));}
        }finally{writingControls=false;}
        refresh();
    }
    private void updateClock(){
        long[] v=bounds();if(v==null){clock.setText(state==null?"Select a local video to set an in/out range.":"Choose exact bounds: 0 ≤ in < out ≤ source frames.");return;}
        try{
            long fps=state.getLong("fps");HighProfileClock.Rate r=new HighProfileClock.Rate(fps,1);
            long n=v[1]-v[0];clock.setText("["+v[0]+", "+v[1]+")  •  "+n+" frames  •  "+stamp(r.boundaryUs(n))+(dirty()?"  •  not saved":"  •  saved"));
        }catch(Exception e){clock.setText("Invalid frame selection.");}
    }
    private static String stamp(long micros){long milli=micros/1000;return String.format(Locale.ROOT,"%02d:%02d.%03d",milli/60000,(milli/1000)%60,milli%1000);}
    private void editChanged(){
        if(isPlaying||playing!=null)stopPreview();
        long[] v=bounds();
        if(v!=null){writingControls=true;try{firstBar.setProgress((int)v[0]);endBar.setProgress((int)v[1]);}finally{writingControls=false;}}
        refresh();
    }
    private SeekBar.OnSeekBarChangeListener bar(boolean in){
        return new SeekBar.OnSeekBarChangeListener(){
            public void onStartTrackingTouch(SeekBar b){stopPreview();}
            public void onStopTrackingTouch(SeekBar b){}
            public void onProgressChanged(SeekBar b,int value,boolean fromUser){if(writingControls||!editable()||!fromUser)return;
                long[] v=bounds();long a=v==null?state.optLong("first"):v[0],z=v==null?state.optLong("end"):v[1],n=state.optLong("frames");
                if(in)a=Math.max(0,Math.min(z-1,value));else z=Math.max(a+1,Math.min(n,value));
                setBounds(a,z);
            }
        };
    }
    private void setBounds(long a,long b){
        writingControls=true;try{first.setText(Long.toString(a));end.setText(Long.toString(b));firstBar.setProgress((int)a);endBar.setProgress((int)b);}finally{writingControls=false;}
        refresh();
    }
    private void step(boolean in,int delta){
        if(!editable())return;stopPreview();long[] v=bounds();if(v==null)v=new long[]{state.optLong("first"),state.optLong("end")};
        if(in)v[0]=Math.max(0,Math.min(v[1]-1,v[0]+delta));else v[1]=Math.max(v[0]+1,Math.min(state.optLong("frames"),v[1]+delta));
        setBounds(v[0],v[1]);
    }
    private <T> void job(String label,Task<T> task,Done<T> done){
        if(busy||dead)return;stopPreview();busy=true;stop.set(false);refresh();say(label);
        WORK.execute(()->{
            try{
                T result=task.work();
                main.post(()->{if(dead)return;busy=false;try{done.display(result);}catch(Exception e){say("Operation stopped: "+message(e));}refresh();});
            }catch(Exception e){
                String m=message(e);main.post(()->{if(dead)return;busy=false;
                    if(storeRoot!=null&&pending==null)try{receiptProblem=HighProfilePendingReceipt.hasReceipt(storeRoot);}catch(Exception ignored){receiptProblem=true;}
                    refresh();say("Operation stopped: "+m+(receiptProblem?" • private receipt retained; reopen for verification.":""));});
            }
        });
    }
    private static String message(Exception e){String m=e.getMessage();if(m==null||m.isEmpty())m=e.getClass().getSimpleName();m=m.replaceAll("[\\r\\n]+"," ");return m.length()>230?m.substring(0,230):m;}
    private void check()throws IOException{if(stop.get()||Thread.currentThread().isInterrupted())throw new IOException("Cancelled");}
    private void pick(){
        if(busy||store==null||pending!=null||receiptProblem)return;
        Intent i=new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("video/mp4")
                .putExtra(Intent.EXTRA_LOCAL_ONLY,true).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        try{startActivityForResult(i,OPEN);}catch(Exception e){say("Android local file picker unavailable.");}
    }
    private void projects(){
        if(pending!=null)return;
        job("Reading private projects",()->new JSONArray(store.list()),list->{
            String[] titles=new String[list.length()];for(int i=0;i<titles.length;i++)titles[i]=list.getJSONObject(i).getString("title");
            if(titles.length==0){say("No experimental projects. Use the local video picker.");return;}
            new AlertDialog.Builder(this).setTitle("Experimental V2 projects").setItems(titles,(d,n)->{
                String id=list.optJSONObject(n).optString("id");job("Opening exact private original",()->{
                    HighProject p=store.open(id);JSONObject st=new JSONObject(p.state());requirePilot(st);p.original(st.getString("revision"));
                    if(!getPreferences(MODE_PRIVATE).edit().putString(prefKey(),id).commit())throw new IOException("Could not save current project selection");
                    project=p;return st;
                },st->{state=st;pairLabel="";syncControls();say("Reopened the exact saved selection.");});
            }).setNegativeButton("Close",null).show();
        });
    }
    private String name(Uri uri){
        try(Cursor c=getContentResolver().query(uri,new String[]{OpenableColumns.DISPLAY_NAME},null,null,null)){if(c!=null&&c.moveToFirst()&&c.getString(0)!=null)return c.getString(0);}
        catch(Exception ignored){}return "Selected local video";
    }
    private String copyImport(Uri uri,File stage)throws Exception{
        MessageDigest hash=MessageDigest.getInstance("SHA-256");long count=0,limit=qa()?QA_MAX_BYTES:PILOT_MAX_INPUT;
        try(InputStream in=getContentResolver().openInputStream(uri);FileOutputStream out=new FileOutputStream(stage)){
            if(in==null)throw new IOException("The selected file is unavailable");
            byte[] block=new byte[131072];
            for(int n;(n=in.read(block))!=-1;){check();if(n==0)continue;
                if(n>limit-count||stage.getUsableSpace()<(128L<<20))throw new IOException("Experimental private staging size/space limit");
                out.write(block,0,n);hash.update(block,0,n);count+=n;}
            if(count<1)throw new IOException("Empty video");out.getFD().sync();
        }
        return hex(hash.digest());
    }
    private void requirePilot(int w,int h,long fps,long frames)throws IOException{
        if(w!=1280||h!=720||fps!=30||frames<1||frames>(qa()?QA_MAX_FRAMES:PILOT_MAX_FRAMES))
            throw new IOException("Experimental editor needs 720p30 AVC, maximum "+(qa()?"96 frames":"120 seconds")+". No conversion or alternate codec is automatic.");
    }
    private void requirePilot(JSONObject s)throws Exception{requirePilot(s.getInt("width"),s.getInt("height"),s.getLong("fps"),s.getLong("frames"));}
    private String[] exactPair(int w,int h,HighProfileClock.Rate rate,int bitrate)throws Exception{
        if(qa())return new String[]{HighProfileCodecs.softwareOnlyCandidates(w,h,rate,false,0).get(0).name,HighProfileCodecs.softwareOnlyCandidates(w,h,rate,true,bitrate).get(0).name};
        return new String[]{HighProfileCodecs.candidates(w,h,rate,false,0,false).get(0).name,HighProfileCodecs.candidates(w,h,rate,true,bitrate,false).get(0).name};
    }
    private String pair(String decoder,String encoder){return (qa()?"SOFTWARE ONLY":"HARDWARE ONLY")+" • decode "+decoder+" • encode "+encoder;}
    private void importVideo(Uri uri){
        job("Copying the local document you selected",()->{
            String stage=store.makeImportStage();
            try{
                File f=new File(stage);String digest=copyImport(uri,f);
                HighProfileVideoRenderer.ProposedSource profile=HighProfileVideoRenderer.inspectAuthorized(this,f,stop);
                requirePilot(profile.width,profile.height,profile.rate.num,profile.frames);
                String[] names=exactPair(profile.width,profile.height,profile.rate,8_000_000);
                tick("Proving every source frame with "+names[0]+". No audio is discarded.");
                if(qa())HighProfileVideoRenderer.proveSoftwareOnlySourceForQualification(this,f,profile,names[0],stop);
                else HighProfileVideoRenderer.proveAuthorizedSource(this,f,profile,names[0],stop);
                check();
                String id=store.importVideo(stage,name(uri),profile.width,profile.height,profile.rate.num,profile.frames,digest);
                HighProject p=store.open(id);JSONObject st=new JSONObject(p.state());
                if(!getPreferences(MODE_PRIVATE).edit().putString(prefKey(),id).commit())throw new IOException("Project saved, but current selection pointer could not be saved; reopen in Projects.");
                project=p;return new Object[]{st,names};
            }finally{store.removeImportStage(stage);}
        },result->{state=(JSONObject)result[0];String[] names=(String[])result[1];pairLabel=pair(names[0],names[1]);mbps.setText("8");syncControls();say("All original frames decoded and verified; exact selection saved.");});
    }
    private void trim(){
        long[] v=bounds();if(!editable()||v==null)return;
        try{String revision=state.getString("revision");HighProject p=project;
            job("Saving exact frame selection",()->new JSONObject(p.trim(revision,v[0],v[1])),st->{state=st;syncControls();say("Exact selection saved and bound to the source revision.");});
        }catch(Exception e){say("Use valid first and exclusive end frame values.");}
    }
    private int bitrate()throws IOException {
        try{long r=Long.parseLong(mbps.getText().toString());if(r<1||r>80)throw new IOException("Choose 1–80 Mbps; exact codec range still applies.");return (int)(r*1_000_000);}
        catch(NumberFormatException e){throw new IOException("Choose a valid encoder target Mbps.");}
    }
    private void checkPair(){
        if(!editable()||dirty())return;
        try{final JSONObject st=new JSONObject(state.toString());final int bitrate=bitrate();final HighProject p=project;
            pairLabel="";
            job("Checking actual device codec advertisements",()->{requirePilot(st);p.original(st.getString("revision"));return exactPair(st.getInt("width"),st.getInt("height"),new HighProfileClock.Rate(st.getLong("fps"),1),bitrate);},
                names->{pairLabel=pair(names[0],names[1]);say("Exact named pair advertises this profile. Execution still required.");});
        }catch(Exception e){say(message(e));}
    }
    private void stopPreview(){
        previewGeneration++;isPlaying=false;playing=null;
        if(player!=null)try{player.stopPlayback();}catch(Exception ignored){}
        if(previewNote!=null)previewNote.setText("Original-media preview • approximate seek, not render evidence");
        if(stopPlay!=null)stopPlay.setEnabled(false);
    }
    private void preview(){
        if(state==null||project==null||dirty()||busy)return;
        try{final JSONObject st=new JSONObject(state.toString());HighProject p=project;
            HighProfileClock.Rate r=new HighProfileClock.Rate(st.getLong("fps"),1);
            final long a=r.boundaryUs(st.getLong("first"))/1000,b=(r.boundaryUs(st.getLong("end"))+999)/1000;
            job("Revalidating private original for preview",()->p.original(st.getString("revision")),path->{
                final int generation=++previewGeneration;previewEndMs=b;
                player.setOnPreparedListener(mp->{
                    if(dead||generation!=previewGeneration)return;playing=mp;mp.setVolume(0,0);stopPlay.setEnabled(true);
                    mp.setOnSeekCompleteListener(checked->{if(checked==playing&&generation==previewGeneration)startPreview(generation);});
                    if(a==0)startPreview(generation);else mp.seekTo(a,MediaPlayer.SEEK_CLOSEST);
                });
                player.setOnErrorListener((mp,x,y)->{if(generation==previewGeneration){stopPreview();say("This device cannot preview the private original; render admission has not changed.");}return true;});
                player.setOnCompletionListener(mp->{if(generation==previewGeneration){stopPreview();say("Preview finished.");}});
                player.setVideoPath(path);previewNote.setText("Opening selected source • seek approximated");
            });
        }catch(Exception e){say(message(e));}
    }
    private void startPreview(int generation){
        if(dead||generation!=previewGeneration||playing==null)return;
        try{player.start();isPlaying=true;stopPlay.setEnabled(true);previewNote.setText("Playing private original • approximate seek");say("Playing selected private original.");monitorPreview(generation);}
        catch(Exception e){stopPreview();say("This device cannot preview the selected source.");}
    }
    private void monitorPreview(int generation){main.postDelayed(()->{
        if(dead||generation!=previewGeneration||!isPlaying)return;
        try{if(player.getCurrentPosition()>=previewEndMs){stopPreview();say("Preview finished.");}else monitorPreview(generation);}
        catch(Exception e){stopPreview();}
    },25);}
    private void render(){
        if(!editable()||dirty())return;
        try{
            final int bitrate=bitrate();JSONObject st=new JSONObject(state.toString());HighProject p=project;
            job("Revalidating exact private source and codec candidates",()->{
                String rev=st.getString("revision");requirePilot(st);File source=new File(p.original(rev));
                int w=st.getInt("width"),h=st.getInt("height");HighProfileClock.Rate rate=new HighProfileClock.Rate(st.getLong("fps"),1);
                long frames=st.getLong("frames"),a=st.getLong("first"),b=st.getLong("end");
                long seconds=(rate.boundaryUs(b-a)+999_999)/1_000_000,estimate=seconds*bitrate/8;
                long limit=Math.max(16L<<20,estimate+estimate/3+(16L<<20));if(limit>(qa()?QA_MAX_BYTES:PILOT_MAX_OUTPUT))throw new IOException("Choice exceeds the bounded experimental output size.");
                String[] names=exactPair(w,h,rate,bitrate);tick("Rendering with "+names[1]+" and "+names[0]+"; no fallback.");
                File output=qa()?HighProfileVideoRenderer.renderSoftwareOnlyForQualification(this,source,w,h,rate,frames,a,b,bitrate,limit,names[0],names[1],stop)
                        :HighProfileVideoRenderer.render(this,source,w,h,rate,frames,a,b,bitrate,limit,names[0],names[1],stop);
                boolean keep=false;
                try{
                    if(!rev.equals(new JSONObject(p.state()).getString("revision")))throw new IOException("Selection changed during rendering");
                    String digest=HighProfilePendingReceipt.digest(new FileInputStream(output),output.length(),stop);check();
                    HighProfilePendingReceipt receipt=HighProfilePendingReceipt.create(st,output,digest,lane,names[0],names[1],bitrate);
                    receipt.verify(getNoBackupFilesDir(),stop);
                    // From here a partial receipt or verified output is retained if commit fails.
                    keep=true;receipt.persist(storeRoot);pending=receipt;
                    return receipt;
                }finally{if(!keep)output.delete();}
            },receipt->{pending=receipt;pairLabel=pair(receipt.decoder,receipt.encoder);say("Native encode and independent decode passed for this exact selection. Save a copy to a location you choose.");});
        }catch(Exception e){say(message(e));}
    }
    private static String hex(byte[] hash){StringBuilder s=new StringBuilder();for(byte b:hash)s.append(String.format(Locale.ROOT,"%02x",b&255));return s.toString();}
    private void save(){
        if(pending==null||busy||receiptProblem)return;
        Intent i=new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("video/mp4")
                .putExtra(Intent.EXTRA_LOCAL_ONLY,true).putExtra(Intent.EXTRA_TITLE,"CUT-experimental-copy.mp4")
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION|Intent.FLAG_GRANT_WRITE_URI_PERMISSION);
        try{startActivityForResult(i,SAVE);}catch(Exception e){say("Android save picker unavailable.");}
    }
    private void copyOutput(Uri uri){
        HighProfilePendingReceipt receipt=pending;HighProject p=project;JSONObject st=state;
        if(receipt==null||p==null||st==null)return;
        job("Copying the verified result to your selected destination",()->{
            if(!receipt.binds(st,lane)||!receipt.binds(new JSONObject(p.state()),lane))throw new IOException("Saved selection no longer matches the verified result");
            p.original(receipt.revision);File f=receipt.verify(getNoBackupFilesDir(),stop);
            try(InputStream in=new FileInputStream(f);OutputStream out=getContentResolver().openOutputStream(uri,"w")){
                if(out==null)throw new IOException("Output destination unavailable");byte[] b=new byte[131072];long count=0;
                for(int n;(n=in.read(b))!=-1;){check();if(n==0)continue;if(n>receipt.bytes-count)throw new IOException("Private output length changed");out.write(b,0,n);count+=n;}
                if(count!=receipt.bytes)throw new IOException("Private output length changed");out.flush();
            }catch(Exception e){throw new IOException("Copy incomplete; the private result is retained. The selected destination may contain a partial file.",e);}
            try{
                if(!receipt.sha.equals(HighProfilePendingReceipt.digest(getContentResolver().openInputStream(uri),receipt.bytes,stop)))
                    throw new IOException("Read-back differed");
            }catch(Exception e){throw new IOException("Destination read-back did not match; private verified result retained. The selected destination may need attention.",e);}
            HighProfilePendingReceipt.clear(storeRoot);pending=null;
            if(!f.delete())throw new IOException("Saved verified copy; private temporary output retained for cleanup.");
            return true;
        },ok->say("Saved and independently verified destination read-back."));
    }
    private void discard(){
        if(pending==null)return;
        new AlertDialog.Builder(this).setTitle("Discard verified private output?")
                .setMessage("The authorized original and exact saved selection are unchanged. Only the generated private MP4 is removed.")
                .setPositiveButton("Discard",(d,n)->job("Discarding verified private result",()->{
                    HighProfilePendingReceipt receipt=pending;File f=receipt.file(getNoBackupFilesDir());
                    if(!f.delete())throw new IOException("Could not remove generated private output.");
                    HighProfilePendingReceipt.clear(storeRoot);pending=null;return true;
                },ok->say("Private result discarded."))).setNegativeButton("Keep",null).show();
    }
    @Override protected void onActivityResult(int request,int result,Intent data){
        super.onActivityResult(request,result,data);if(result!=RESULT_OK||data==null||data.getData()==null)return;
        Uri uri=data.getData();if(!"content".equals(uri.getScheme())){say("Choose a document through Android's local file picker.");return;}
        if(request==OPEN&&pending==null&&!receiptProblem)importVideo(uri);else if(request==SAVE&&pending!=null&&!receiptProblem)copyOutput(uri);
    }
}
