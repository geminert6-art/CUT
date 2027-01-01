package org.geminert6.cut;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.graphics.Typeface;
import android.media.MediaPlayer;
import android.net.Uri;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.Handler;
import android.os.Looper;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.widget.*;
import cutnative.*;
import java.io.File;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;
import org.json.JSONObject;

/** Compiled only into the disposable paired-editor QA app. Never an ordinary editor or device fallback. */
public final class PairEditorActivity extends Activity{
    static final String STORE="CUT-paired-editor-software-qa",PREFS="CUT-paired-editor-index";
    static final int PICK=170,SAVE=171;
    private static final int FG=0xffeff0ed,SOFT=0xffb6b4a8,GOLD=0xffffcf86,BG=0xff171917;
    private static final ExecutorService IO=Executors.newSingleThreadExecutor();
    private final Handler main=new Handler(Looper.getMainLooper());private final AtomicBoolean stop=new AtomicBoolean();
    private CancellationSignal documents=new CancellationSignal();
    private File root,area;private HighPairStore store;private HighPairProject project;private JSONObject state,pending;
    private boolean dead,busy,ready,setting,previewing,stale;private int waiting,previewGeneration;
    private TextView note,selection,clock,previewNote;private EditText from,to;private VideoView video;
    private Button enter,open,projects,apply,render,preview,stopPreview,save,discard,cancel;
    private LinearLayout body;private AlertDialog discardDialog;
    interface Work<T>{T get()throws Exception;}interface Done<T>{void set(T r)throws Exception;}
    private <T> void job(String label,Work<T> task,Done<T> done){
        if(dead||busy)return;endPreview();busy=true;stop.set(false);documents=new CancellationSignal();note.setText(label);sync();
        IO.execute(()->{try{T result=task.get();main.post(()->{if(dead)return;busy=false;try{done.set(result);}catch(Exception e){note.setText(msg(e));}sync();});}
            catch(Exception e){String m=msg(e);main.post(()->{if(dead)return;busy=false;note.setText(m);sync();});}});
    }
    private static String msg(Exception e){String s=e.getMessage();if(s==null||s.isEmpty())s="Operation did not complete";s=s.replace('\n',' ').replace('\r',' ');
        return "Stopped: "+s.substring(0,Math.min(210,s.length()));}
    private int px(int n){return (int)(n*getResources().getDisplayMetrics().density+0.5f);}
    private TextView label(String text,int sp,int color,String tag){
        TextView v=new TextView(this);v.setText(text);v.setTextSize(sp);v.setTextColor(color);v.setTag(tag);v.setPadding(0,px(5),0,px(5));body.addView(v);return v;
    }
    private Button button(String text,String tag,Runnable r){Button v=new Button(this);v.setAllCaps(false);v.setText(text);v.setTag(tag);v.setOnClickListener(w->r.run());body.addView(v);return v;}
    private EditText number(String name,String tag){
        label(name,14,SOFT,tag+"-label");EditText e=new EditText(this);e.setSingleLine();e.setTextColor(FG);e.setTag(tag);e.setContentDescription(name);
        e.setInputType(InputType.TYPE_CLASS_NUMBER);e.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(3)});
        e.addTextChangedListener(new TextWatcher(){public void beforeTextChanged(CharSequence s,int a,int b,int c){}public void onTextChanged(CharSequence s,int a,int b,int c){if(!setting)sync();}public void afterTextChanged(Editable e){}});
        body.addView(e);return e;
    }
    @Override protected void onCreate(Bundle b){super.onCreate(b);
        if(!HighProfileQaBuild.PAIRED_EDITOR_QA){finish();return;}
        ScrollView scroll=new ScrollView(this);scroll.setFillViewport(true);scroll.setBackgroundColor(BG);body=new LinearLayout(this);body.setOrientation(LinearLayout.VERTICAL);
        body.setPadding(px(24),px(20),px(24),px(28));body.setGravity(Gravity.START);scroll.addView(body);setContentView(scroll);
        label("CUT   /   EXPERIMENTAL LAB",12,GOLD,"brand").setLetterSpacing(.16f);
        label("Paired cut",31,FG,"title").setTypeface(Typeface.DEFAULT,Typeface.BOLD);
        label("SOFTWARE ONLY  ·  API 34 x86_64 emulator",15,GOLD,"lane");
        label("A short, exact picture-and-stereo trim. 1280 × 720 · 30 fps · 1–96 frames · 96 MiB input. One limited-range Rec.709 AVC track followed by one 48 kHz stereo AAC-LC track. No silent conversion, hardware fallback or 4K mode.",15,SOFT,"bounds");
        enter=button("Enter paired software lab","enter",this::activate);
        open=button("Open a local MP4…","open",()->document(PICK));projects=button("Reopen a saved project…","projects",this::chooseProject);
        selection=label("No source loaded",15,FG,"selection");from=number("First frame (inclusive)","first");to=number("End frame (exclusive)","end");
        clock=label("Enter a frame range.",15,GOLD,"clock");apply=button("Apply linked trim","apply",this::trim);
        render=button("Render and verify both tracks","render",this::render);cancel=button("Cancel current operation","cancel",()->{stop.set(true);documents.cancel();note.setText("Cancelling. A completed atomic change is not rolled back.");});
        label("Output preview",19,FG,"preview-title");previewNote=label("Preview plays only a finished, verified private MP4 using Android playback. Speaker output and frame-accurate live monitoring are not certified.",14,SOFT,"preview-note");
        video=new VideoView(this);video.setTag("video");body.addView(video,new LinearLayout.LayoutParams(-1,px(176)));video.setVisibility(View.GONE);
        preview=button("Play verified picture + stereo","preview",this::preview);stopPreview=button("Stop preview","stop-preview",()->{endPreview();sync();});
        save=button("Save verified copy as…","save",()->document(SAVE));discard=button("Discard private render…","discard",this::discard);
        note=label("Opt in to the emulator pilot. Ordinary CUT projects are separate.",15,GOLD,"status");note.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
        sync();
    }
    private void activate(){
        if(ready)return;
        job("Checking the explicit software-only environment…",()->{
            HighProfileCodecs.requireSoftwareGuest(1280,720,new HighProfileClock.Rate(30,1));
            root=getNoBackupFilesDir().getCanonicalFile();area=new File(root,STORE);store=Cutnative.openHighPairStore(area.getPath());
            JSONObject j=PairEditorFiles.read(area);String id=j==null?getSharedPreferences(PREFS,MODE_PRIVATE).getString("current",null):j.getString("id");
            if(id!=null){HighPairProject p=store.open(id);JSONObject s=new JSONObject(p.state());p.files(s.getString("revision"));if(j!=null){
                    // A sound but old output may be discarded, not exported or previewed under the new cut.
                    if(j.getString("rev").equals(s.getString("revision")))PairEditorFiles.verify(root,p,j,stop);else PairEditorFiles.verifyBytes(root,j,stop);
                }
                return new Object[]{p,s,j};}return new Object[]{null,null,null};
        },r->{ready=true;project=(HighPairProject)r[0];state=(JSONObject)r[1];pending=(JSONObject)r[2];stale=pending!=null&&!pending.getString("rev").equals(state.getString("revision"));fields();
            note.setText(stale?"Recovered a stale render. Discard the private render to return to the newer selection.":pending!=null?"Recovered verified private pair. Save a new copy or discard this render.":state!=null?"Reopened source and linked selection.":"Ready. Choose a local MP4; CUT will not modify it.");});
    }
    private void fields(){setting=true;try{from.setText(state==null?"":state.optString("first"));to.setText(state==null?"":state.optString("end"));}finally{setting=false;}}
    private long[] range(){
        if(state==null)return null;try{int a=Integer.parseInt(from.getText().toString()),b=Integer.parseInt(to.getText().toString());return a>=0&&a<b&&b<=state.getLong("frames")?new long[]{a,b}:null;}
        catch(Exception e){return null;}
    }
    private void sync(){if(note==null)return;
        boolean idle=!busy&&waiting==0&&!dead, edit=idle&&ready&&pending==null,has=state!=null;
        long[] r=range();boolean changed=has&&r!=null&&(r[0]!=state.optLong("first")||r[1]!=state.optLong("end"));
        enter.setEnabled(idle&&!ready);open.setEnabled(edit);projects.setEnabled(edit);from.setEnabled(edit&&has);to.setEnabled(edit&&has);apply.setEnabled(edit&&changed);
        render.setEnabled(edit&&has&&r!=null&&!changed);cancel.setEnabled(busy);
        boolean out=idle&&ready&&pending!=null;preview.setEnabled(out&&!previewing&&!stale);stopPreview.setEnabled(previewing);save.setEnabled(out&&!stale);discard.setEnabled(out);
        selection.setText(has?state.optLong("frames")+" source frames · original + linked stereo retained":"No source loaded");
        clock.setText(r==null?(has?"Enter a valid half-open frame range.":"No range selected"):
                "["+r[0]+", "+r[1]+") · "+(r[1]-r[0])+" frames · "+((r[1]-r[0])*1600)+" stereo sample pairs"+(changed?" · not applied":" · saved"));
    }
    private void document(int op){
        if(busy||waiting!=0||!ready||stale||(op==PICK&&pending!=null)||(op==SAVE&&pending==null))return;
        endPreview();Intent i=new Intent(op==PICK?Intent.ACTION_OPEN_DOCUMENT:Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("video/mp4")
            .putExtra(Intent.EXTRA_LOCAL_ONLY,true).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        if(op==SAVE)i.addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION).putExtra(Intent.EXTRA_TITLE,"CUT-paired-trim.mp4");
        waiting=op;sync();try{startActivityForResult(i,op);}catch(Exception e){waiting=0;note.setText("Android document picker unavailable.");sync();}
    }
    @Override protected void onActivityResult(int req,int code,Intent data){super.onActivityResult(req,code,data);if(req!=waiting||waiting==0)return;
        waiting=0;sync();if(code!=RESULT_OK||data==null||data.getData()==null){note.setText("Picker cancelled. Source and private result unchanged.");return;}
        Uri uri=data.getData();if(!"content".equals(uri.getScheme())){note.setText("Select a local document through Android Files.");return;}
        if(req==PICK&&pending==null)loadDocument(uri);else if(req==SAVE&&pending!=null)publish(uri);
    }
    private void loadDocument(Uri uri){
        job("Copying and proving both selected tracks…",()->{
            HighPairStage stage=store.makeStage();try{String h=PairEditorFiles.copySelected(getContentResolver(),uri,new File(stage.originalPath()),stop,documents);
                HighPairProject p=HighPairNative.importStage(this,stage,h,stop);JSONObject s=new JSONObject(p.state());p.files(s.getString("revision"));
                if(!getSharedPreferences(PREFS,MODE_PRIVATE).edit().putString("current",s.getString("id")).commit())throw new IOException("Project committed. Reopen it in Saved projects.");
                return new Object[]{p,s};}finally{stage.discard();}
        },v->{project=(HighPairProject)v[0];state=(JSONObject)v[1];fields();note.setText("Imported and verified both tracks. Original preserved.");});
    }
    private void chooseProject(){
        job("Reading paired lab projects…",()->{File d=new File(area,"projects");if(!d.equals(d.getCanonicalFile()))throw PairEditorFiles.bad();
            File[] files=d.listFiles();if(files==null||files.length>24)throw PairEditorFiles.bad();ArrayList<String> ids=new ArrayList<>();
            for(File f:files){String id=f.getName();if(id.matches(PairEditorFiles.UUID)&&f.equals(f.getCanonicalFile())&&f.isDirectory())ids.add(id);}
            String[] items=ids.toArray(new String[0]);Arrays.sort(items);return items;
        },ids->{if(ids.length==0){note.setText("No paired projects yet.");return;}
            String[] names=new String[ids.length];for(int n=0;n<names.length;n++)names[n]="Paired project · "+ids[n].substring(0,8);
            new AlertDialog.Builder(this).setTitle("Saved paired projects").setItems(names,(d,n)->job("Checking project and source integrity…",()->{
                HighPairProject p=store.open(ids[n]);JSONObject s=new JSONObject(p.state());p.files(s.getString("revision"));
                if(!getSharedPreferences(PREFS,MODE_PRIVATE).edit().putString("current",ids[n]).commit())throw new IOException("Could not save current project.");
                return new Object[]{p,s};},r->{project=(HighPairProject)r[0];state=(JSONObject)r[1];fields();note.setText("Reopened source and linked selection.");}))
                    .setNegativeButton("Close",null).show();
        });
    }
    private void trim(){long[] r=range();if(r==null||pending!=null)return;String rev=state.optString("revision");HighPairProject p=project;
        job("Saving one selection for video and stereo…",()->{NativeMedia.check(stop);return new JSONObject(p.trim(rev,r[0],r[1]));},s->{state=s;fields();note.setText("Exact linked selection saved.");});}
    private static final class RenderReply{
        final JSONObject receipt;final String problem;
        RenderReply(JSONObject j,String m){receipt=j;problem=m;}
    }
    // Software-only paired jobs are serialized. If a durable receipt exists but
    // cannot be reverified, block edits instead of presenting a fresh-render UI.
    // Enter again (or reopen) to recover. A mere .new is not a durable receipt.
    private void render(){if(project==null||pending!=null||!ready)return;String rev=state.optString("revision");HighPairProject p=project;
        job("Rendering with named software AVC + AAC codecs; independently decoding output…",()->{
            HighPairNative.Output output=null;
            try{
                if(PairEditorFiles.read(area)!=null)throw new IOException("A previous result must be reopened before rendering.");
                output=HighPairNative.render(this,p,rev,stop);
                return new RenderReply(PairEditorFiles.keep(root,area,p,output,stop),null);
            }catch(Exception e){
                JSONObject durable;
                try{durable=PairEditorFiles.read(area);}
                catch(Exception uncertain){return new RenderReply(null,"Private receipt could not be read; no result was removed.");}
                if(durable!=null){
                    try{PairEditorFiles.verify(root,p,durable,new AtomicBoolean(false));return new RenderReply(durable,null);}
                    catch(Exception uncertain){return new RenderReply(null,"A retained private receipt needs reopen or review before editing.");}
                }
                if(output!=null)PairEditorFiles.removeGenerated(root,output.file);
                throw e;
            }
        },reply->{
            if(reply.problem!=null){ready=false;pending=null;stale=false;note.setText(reply.problem+" Enter paired software lab again to recover.");}
            else{pending=reply.receipt;stale=false;note.setText("Both tracks rendered and independently verified. Preview or save a new copy.");}
        });
    }
    private void endPreview(){previewGeneration++;previewing=false;if(video!=null){try{video.stopPlayback();}catch(Exception ignored){}video.setVisibility(View.GONE);}
        if(previewNote!=null)previewNote.setText("Finished MP4 only · Android playback · stereo depends on your output. Not exact live monitoring or export proof.");}
    private void confirmPlayback(int generation,String proof){
        if(generation==previewGeneration&&previewing&&!dead)
            previewNote.setText("Playing verified paired MP4 · "+proof+" observed · Android playback, not a frame-accurate monitor.");
    }
    private void observePlayback(int generation,int previous){
        main.postDelayed(()->{
            if(generation!=previewGeneration||!previewing||dead)return;
            try{int now=video.getCurrentPosition();
                if(video.isPlaying()&&now>previous&&previous>=0){confirmPlayback(generation,"media-clock advance");return;}
                observePlayback(generation,now);
            }catch(Exception ignored){/* First-frame event may still prove playback. */}
        },40);
    }
    private void preview(){HighPairProject p=project;JSONObject j=pending;if(j==null)return;
        job("Rechecking the finished pair…",()->PairEditorFiles.verify(root,p,j,stop),f->{final int generation=++previewGeneration;previewing=true;video.setVisibility(View.VISIBLE);
            video.setOnErrorListener((m,x,y)->{if(generation==previewGeneration){endPreview();note.setText("Playback unavailable; verified private output retained.");sync();}return true;});
            video.setOnCompletionListener(m->{if(generation==previewGeneration){endPreview();sync();}});
            video.setOnInfoListener((m,what,extra)->{
                if(what==MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START)confirmPlayback(generation,"first displayed-frame event");return false;
            });
            video.setOnPreparedListener(m->{if(generation!=previewGeneration||dead)return;
                m.setVolume(1f,1f);previewNote.setText("Starting private paired playback; waiting for presentation evidence.");video.start();
                observePlayback(generation,-1);
            });
            video.setVideoPath(f.getPath());note.setText("Opening private paired output for playback.");});}
    private boolean clear(JSONObject j)throws Exception{File f=PairEditorFiles.file(root,j);PairEditorFiles.receipt(area).delete();if(PairEditorFiles.read(area)!=null)throw new IOException("No private cleanup performed: receipt still present.");
        try{PairEditorFiles.removeGenerated(root,f);return true;}catch(Exception e){return false;}}
    private void publish(Uri uri){JSONObject j=pending;HighPairProject p=project;
        job("Writing a new file; CUT will reopen it and compare every byte…",()->{PairEditorFiles.copyVerified(getContentResolver(),uri,root,p,j,stop,documents);
            return clear(j);},clean->{pending=null;stale=false;note.setText("Saved and verified destination read-back. Source unchanged."+(clean?"":" A private temporary file could not be removed."));});}
    // Same QA-only Activity: instrumentation presses the real visible dialog
    // buttons. No destructive action is exposed via Intent or test provider.
    AlertDialog discardDialogForQa(){return discardDialog;}
    private void discard(){JSONObject j=pending;discardDialog=new AlertDialog.Builder(this).setTitle("Discard this rendered copy?")
            .setMessage("The original, embedded stereo and saved trim stay intact.").setNegativeButton("Keep",null)
            .setPositiveButton("Discard render",(d,n)->job("Discarding only the generated copy…",()->{PairEditorFiles.verifyBytes(root,j,stop);return clear(j);},clean->{pending=null;stale=false;note.setText(clean?"Private render discarded. Source and trim unchanged.":"Receipt cleared; a private temporary file could not be removed. Source and trim unchanged.");})).create();discardDialog.setOnDismissListener(d->discardDialog=null);discardDialog.show();}
    @Override protected void onStop(){endPreview();sync();super.onStop();}
    @Override protected void onDestroy(){dead=true;stop.set(true);documents.cancel();endPreview();main.removeCallbacksAndMessages(null);super.onDestroy();}
}
