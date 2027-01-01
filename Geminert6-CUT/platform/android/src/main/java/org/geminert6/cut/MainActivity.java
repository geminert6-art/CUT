package org.geminert6.cut;

import android.app.*;
import android.content.*;
import android.content.res.Configuration;
import android.database.Cursor;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.media.MediaPlayer;
import android.net.Uri;
import android.os.*;
import android.provider.OpenableColumns;
import android.view.*;
import android.widget.*;
import cutnative.*;
import org.json.*;
import java.io.*;
import java.security.MessageDigest;
import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicBoolean;

/** Local, native editing desk. The only external I/O is an explicit Android
 * document picker or user-selected save destination. */
public final class MainActivity extends Activity {
    private static final int PICK_VIDEO=101,PICK_BUNDLE=102,SAVE=103;
    private static final int BG=0xff101114,PANEL=0xff191b1f,EDGE=0xff343841,TEXT=0xffeeeff0,MUTED=0xffadb1ba,ACCENT=0xffd7c09a,WARN=0xffe8ad97;
    private static final ExecutorService worker=Executors.newSingleThreadExecutor();private final AtomicBoolean cancel=new AtomicBoolean();private final Handler main=new Handler(Looper.getMainLooper());
    private Store store;private Project project;
    private JSONObject state;private JSONArray projects=new JSONArray();
    private int selected=-1;private boolean busy=false,dead=false,ready=false;
    private String pendingSave,pendingDigest;private boolean pendingVideo;
    private TextView status,title,previewNote,selectedInfo;private LinearLayout root,track,inspector,commands;
    private ProgressBar progress;private Button cancelBtn,saveBtn;
    private VideoView player;private MediaPlayer playing;private long previewEndMs;private int previewGeneration;private boolean isPlaying;

    interface Job<T>{T run()throws Exception;} interface Complete<T>{void show(T result)throws Exception;}
    @Override public void onCreate(Bundle previous){
        super.onCreate(previous);
        getWindow().setStatusBarColor(BG);getWindow().setNavigationBarColor(BG);if(Build.VERSION.SDK_INT>=30)getWindow().setDecorFitsSystemWindows(false);getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        build();
        run("Preparing private workspace",()->{
            File dir=new File(getNoBackupFilesDir(),"CUT").getCanonicalFile();
            store=Cutnative.openStore(dir.getAbsolutePath());String resume=getPreferences(MODE_PRIVATE).getString("pending","");
            String expected=getPreferences(MODE_PRIVATE).getString("pending_digest","");
            if(!resume.isEmpty()&&!expected.isEmpty()){
                try{if(expected.equals(store.stageDigest(resume))){pendingSave=resume;pendingDigest=expected;pendingVideo=getPreferences(MODE_PRIVATE).getBoolean("pending_video",false);}}catch(Exception ignored){}
            }
            store.sweepStages(pendingSave==null?"":pendingSave);
            cleanupWork();
            JSONArray all=new JSONArray(store.list());projects=all;
            String last=getPreferences(MODE_PRIVATE).getString("workspace","");
            if(!last.isEmpty()){for(int i=0;i<all.length();i++){if(last.equals(all.getJSONObject(i).getString("id"))){project=store.open(last);return new JSONObject(project.state());}}}
            return null;
        },result->{ready=true;state=result;selected=result==null?-1:0;if(pendingSave!=null)saveBtn.setVisibility(View.VISIBLE);render();notice(result==null?"New workspace or open a portable project":"Private workspace reopened");});
    }
    @Override public void onConfigurationChanged(Configuration config){super.onConfigurationChanged(config);stopPreview();build();render();}
    @Override protected void onStop(){super.onStop();stopPreview();if(busy)cancel.set(true);}
    @Override protected void onDestroy(){dead=true;cancel.set(true);stopPreview();main.removeCallbacksAndMessages(null);super.onDestroy();}
    private int dp(float n){return (int)(getResources().getDisplayMetrics().density*n+.5f);}
    private GradientDrawable bg(int color,int border,int radius){GradientDrawable d=new GradientDrawable();d.setColor(color);d.setCornerRadius(dp(radius));if(border!=color)d.setStroke(dp(1),border);return d;}
    private TextView text(String s,float size,int color,boolean bold){TextView v=new TextView(this);v.setText(s);v.setTextColor(color);v.setTextSize(size);v.setIncludeFontPadding(false);v.setTypeface(Typeface.create("sans-serif",bold?Typeface.BOLD:Typeface.NORMAL));return v;}
    private Button button(String s,Runnable click){Button b=new Button(this);b.setText(s);b.setTextColor(TEXT);b.setTextSize(13);b.setAllCaps(false);b.setMinHeight(dp(48));b.setPadding(dp(10),0,dp(10),0);b.setBackground(bg(PANEL,EDGE,8));b.setOnClickListener(v->click.run());return b;}
    private void row(LinearLayout parent,View... items){LinearLayout r=new LinearLayout(this);r.setOrientation(LinearLayout.HORIZONTAL);for(View v:items){LinearLayout.LayoutParams p=new LinearLayout.LayoutParams(0,-2,1);p.setMargins(dp(3),dp(3),dp(3),dp(3));r.addView(v,p);}parent.addView(r,new LinearLayout.LayoutParams(-1,-2));}
    private void section(LinearLayout par,String label){TextView t=text(label,11,ACCENT,true);t.setLetterSpacing(.12f);t.setPadding(dp(5),dp(15),0,dp(7));par.addView(t);}
    private void notice(String s){if(status!=null)status.setText(s);}
    private boolean ensure(){if(!ready){notice("Private workspace unavailable. Reopen CUT.");return false;}if(busy){notice("Wait or cancel the current operation.");return false;}return true;}
    private void build(){
        root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);root.setPadding(dp(14),dp(10),dp(14),dp(10));root.setBackgroundColor(BG);
        if(Build.VERSION.SDK_INT>=30)root.setOnApplyWindowInsetsListener((view,insets)->{android.graphics.Insets safe=insets.getInsets(WindowInsets.Type.systemBars()|WindowInsets.Type.displayCutout());view.setPadding(dp(14)+safe.left,dp(10)+safe.top,dp(14)+safe.right,dp(10)+safe.bottom);return insets;});
        LinearLayout header=new LinearLayout(this);header.setGravity(Gravity.CENTER_VERTICAL);
        TextView logo=text("CUT",30,TEXT,true);logo.setLetterSpacing(.1f);header.addView(logo);
        title=text("PRIVATE WORKSPACE",12,ACCENT,false);LinearLayout.LayoutParams name=new LinearLayout.LayoutParams(0,-2,1);name.setMargins(dp(18),0,0,0);header.addView(title,name);
        Button open=button("Projects",()->showProjects());header.addView(open);root.addView(header);
        commands=new LinearLayout(this);commands.setOrientation(LinearLayout.VERTICAL);root.addView(commands);
        row(commands,button("+ Video",()->pickVideo()),button("Open .g6",()->choose(PICK_BUNDLE)),button("Save .g6",()->pack()),button("Render",()->export()));
        if(HighProfileQaBuild.COLOR_PILOT){
            row(commands,button("Paired Color Pilot · experimental",()->{
                if(!ensure())return;
                new AlertDialog.Builder(this).setTitle("Enter the separate Color Pilot?")
                    .setMessage("This nonproduction lab is limited to the named software pipeline on API 34 x86_64 emulator. Real phones, the ordinary editor, hardware and UHD are not certified. Only one exact short paired input and explicitly chosen local Files/Downloads .cube are admitted. Original files are never replaced.")
                    .setNegativeButton("Stay in the desk",null).setPositiveButton("Open pilot",(d,n)->{
                        stopPreview();startActivity(new Intent().setClassName(getPackageName(),"org.geminert6.cut.LookEditorActivity"));
                    }).show();
            }));
        }
        boolean wide=getResources().getConfiguration().screenWidthDp>=700;
        LinearLayout content=new LinearLayout(this);content.setOrientation(wide?LinearLayout.HORIZONTAL:LinearLayout.VERTICAL);root.addView(content,new LinearLayout.LayoutParams(-1,0,1));
        LinearLayout stage=new LinearLayout(this);stage.setOrientation(LinearLayout.VERTICAL);
        LinearLayout.LayoutParams stageParams=wide?new LinearLayout.LayoutParams(0,-1,1.3f):new LinearLayout.LayoutParams(-1,-2);
        content.addView(stage,stageParams);
        section(stage,"MONITOR");
        FrameLayout view=new FrameLayout(this);view.setBackground(bg(Color.BLACK,EDGE,8));int previewH=wide?Math.max(130,getResources().getConfiguration().screenHeightDp-245):Math.min(220,Math.max(110,(getResources().getConfiguration().screenWidthDp-44)*9/16));stage.addView(view,new LinearLayout.LayoutParams(-1,dp(previewH)));
        player=new VideoView(this);FrameLayout.LayoutParams vp=new FrameLayout.LayoutParams(-1,-1,Gravity.CENTER);view.addView(player,vp);player.setContentDescription("Selected original video monitor");
        previewNote=text("Select a clip to preview its original",12,MUTED,false);previewNote.setPadding(dp(4),dp(6),dp(4),dp(6));stage.addView(previewNote);
        row(stage,button("▶ Play selection",()->preview()),button("■ Stop",()->stopPreview()));
        ScrollView scroll=new ScrollView(this);scroll.setFillViewport(false);
        LinearLayout details=new LinearLayout(this);details.setOrientation(LinearLayout.VERTICAL);details.setPadding(dp(wide?12:0),0,0,dp(4));scroll.addView(details);content.addView(scroll,wide?new LinearLayout.LayoutParams(0,-1,1):new LinearLayout.LayoutParams(-1,0,1));
        section(details,"TIMELINE");
        HorizontalScrollView horizontal=new HorizontalScrollView(this);horizontal.setHorizontalScrollBarEnabled(true);track=new LinearLayout(this);track.setOrientation(LinearLayout.HORIZONTAL);horizontal.addView(track);details.addView(horizontal,new LinearLayout.LayoutParams(-1,dp(84)));
        row(details,button("Undo",()->change(p->p.undo())),button("Redo",()->change(p->p.redo())));
        section(details,"INSPECTOR");
        inspector=new LinearLayout(this);inspector.setOrientation(LinearLayout.VERTICAL);details.addView(inspector);
        status=text("Opening CUT…",12,MUTED,false);status.setPadding(dp(6),dp(6),dp(6),dp(5));root.addView(status);
        progress=new ProgressBar(this,null,android.R.attr.progressBarStyleHorizontal);progress.setIndeterminate(true);progress.setVisibility(View.GONE);root.addView(progress,new LinearLayout.LayoutParams(-1,dp(5)));
        LinearLayout bottom=new LinearLayout(this);saveBtn=button("Save last verified output",()->saveOptions());saveBtn.setVisibility(pendingSave==null?View.GONE:View.VISIBLE);cancelBtn=button("Cancel work",()->{cancel.set(true);notice("Cancelling at the next safe boundary…");});cancelBtn.setVisibility(busy?View.VISIBLE:View.GONE);bottom.addView(saveBtn,new LinearLayout.LayoutParams(0,-2,1));bottom.addView(cancelBtn,new LinearLayout.LayoutParams(0,-2,1));root.addView(bottom);
        setContentView(root);
    }
    private <T> void run(String label,Job<T> job,Complete<T> finish){
        if(busy||dead)return;stopPreview();busy=true;cancel.set(false);notice(label);progress.setVisibility(View.VISIBLE);cancelBtn.setVisibility(View.VISIBLE);
        worker.execute(()->{
            try{T result=job.run();main.post(()->{if(dead)return;done();try{finish.show(result);}catch(Exception e){showError(e);}});}
            catch(Exception|LinkageError e){main.post(()->{if(!dead){done();showError(e);}});}
        });
    }
    private void done(){busy=false;progress.setVisibility(View.GONE);cancelBtn.setVisibility(View.GONE);}
    private void showError(Throwable t){String m=t.getMessage();if(m==null||m.trim().isEmpty())m="Native media operation unavailable on this device.";m=m.replaceAll("[\\r\\n]+"," ");if(m.length()>230)m=m.substring(0,230);notice(m);new AlertDialog.Builder(this).setTitle("CUT stopped safely").setMessage(m+" Existing originals and previous saved revisions are not replaced.").setPositiveButton("OK",null).show();}
    private JSONObject doc(){return state==null?null:state.optJSONObject("document");}
    private JSONArray clips(){JSONObject d=doc();return d==null?new JSONArray():d.optJSONArray("clips");}
    private JSONObject clip(int i){JSONArray c=clips();return c!=null&&i>=0&&i<c.length()?c.optJSONObject(i):null;}
    private JSONObject selectedClip(){return clip(selected);}
    private JSONObject source(String id){JSONObject d=doc();if(d==null)return null;JSONArray a=d.optJSONArray("sources");for(int i=0;a!=null&&i<a.length();i++){JSONObject o=a.optJSONObject(i);if(o!=null&&id.equals(o.optString("assetId")))return o;}return null;}
    private String assetLabel(String id){JSONArray a=state==null?null:state.optJSONArray("assets");for(int i=0;a!=null&&i<a.length();i++){JSONObject o=a.optJSONObject(i);if(o!=null&&id.equals(o.optString("id")))return o.optString("label","Original");}return "Original";}
    private boolean missing(String id){JSONArray a=state==null?null:state.optJSONArray("missing");for(int i=0;a!=null&&i<a.length();i++)if(id.equals(a.optString(i)))return true;return false;}
    private long asFrame(JSONObject t){if(t==null)return -1;long n=t.optLong("numerator",-1),d=t.optLong("denominator",0);if(n<0||d<1||n>7200L*d)return -1;return n*30%d==0?n*30/d:-1;}
    private double seconds(JSONObject t){return t==null?0:(double)t.optLong("numerator")/Math.max(1,t.optLong("denominator",1));}
    private String clockText(double sec){long ms=(long)Math.round(sec*1000);return String.format(Locale.US,"%02d:%02d.%03d",ms/60000,(ms/1000)%60,ms%1000);}
    private void render(){
        if(title==null)return;title.setText(state==null?"PRIVATE WORKSPACE":state.optString("title"));
        track.removeAllViews();inspector.removeAllViews();JSONArray list=clips();
        if(list==null||list.length()==0){TextView empty=text("＋  Add a qualified video\nYour editable sequence appears here.",13,MUTED,false);empty.setPadding(dp(15),dp(14),dp(15),dp(14));track.addView(empty);inspector.addView(text("No clip selected.",14,MUTED,false));previewNote.setText("Select a video to begin");return;}
        selected=Math.max(0,Math.min(selected,list.length()-1));double cursor=0;
        for(int i=0;i<list.length();i++){JSONObject c=list.optJSONObject(i);final int index=i;double length=seconds(c.optJSONObject("end"))-seconds(c.optJSONObject("start"));String id=c.optString("assetId");LinearLayout item=new LinearLayout(this);item.setOrientation(LinearLayout.VERTICAL);item.setGravity(Gravity.CENTER_VERTICAL);item.setPadding(dp(10),dp(7),dp(10),dp(7));item.setBackground(bg(i==selected?0xff443b2f:PANEL,i==selected?ACCENT:EDGE,5));TextView name=text(assetLabel(id),13,TEXT,true);name.setMaxLines(1);name.setEllipsize(android.text.TextUtils.TruncateAt.END);item.addView(name);TextView time=text(clockText(cursor)+" • "+clockText(length),10,missing(id)?WARN:MUTED,false);item.addView(time);if(c.optBoolean("muted"))item.addView(text("MUTED",10,ACCENT,true));LinearLayout.LayoutParams p=new LinearLayout.LayoutParams(dp((float)Math.max(126,Math.min(250,110+length*12))),dp(73));p.setMargins(dp(3),dp(3),dp(3),dp(3));track.addView(item,p);item.setContentDescription(assetLabel(id)+", "+clockText(length)+(missing(id)?", source missing":""));item.setFocusable(true);item.setOnClickListener(v->{if(!busy){stopPreview();selected=index;render();}});cursor+=length;}
        JSONObject c=selectedClip();String asset=c.optString("assetId"),clipId=c.optString("id");JSONObject s=source(asset),v=s==null?null:s.optJSONObject("video");long start=asFrame(c.optJSONObject("start")),end=asFrame(c.optJSONObject("end"));long max=v==null?-1:asFrame(v.optJSONObject("duration"));
        selectedInfo=text(assetLabel(asset)+"  ·  "+clockText(cursor)+" total",15,TEXT,true);inspector.addView(selectedInfo);
        TextView range=text("Source "+clockText(seconds(c.optJSONObject("start")))+" → "+clockText(seconds(c.optJSONObject("end")))+(missing(asset)?"  ·  MISSING":""),12,MUTED,false);range.setPadding(0,dp(7),0,dp(7));inspector.addView(range);
        boolean frameProfile=v!=null&&"cfr".equals(v.optString("timing"))&&asFrame(v.optJSONObject("duration"))>=0&&v.optJSONObject("frameRate")!=null&&v.optJSONObject("frameRate").optLong("numerator")==30&&v.optJSONObject("frameRate").optLong("denominator")==1&&start>=0&&end>start&&max>=end;
        Button trim=button("Trim",()->frameDialog(false,start,end,max,clipId));Button split=button("Split",()->frameDialog(true,start,end,max,clipId));trim.setEnabled(frameProfile);split.setEnabled(frameProfile&&end-start>1);row(inspector,trim,split);
        Button left=button("← Earlier",()->change(p->p.reorder(clipId,selected-1)));Button right=button("Later →",()->change(p->p.reorder(clipId,selected+1)));left.setEnabled(selected>0);right.setEnabled(selected<list.length()-1);row(inspector,left,right);
        boolean muted=c.optBoolean("muted");boolean audio=s!=null&&s.optJSONObject("audio")!=null;Button mute=button(muted?"Unmute":"Mute",()->change(p->p.audio(clipId,!muted,c.optInt("gainMilliDb",0))));mute.setEnabled(audio);Button volume=button("Gain",()->gainDialog(c));volume.setEnabled(audio);row(inspector,mute,volume);
        Button remove=button("Remove clip",()->{if(ensure())new AlertDialog.Builder(this).setTitle("Remove this clip?").setMessage("The original stays in this private project, and Undo can restore the clip.").setPositiveButton("Remove",(d,w)->change(p->p.remove(clipId))).setNegativeButton("Keep",null).show();});inspector.addView(remove);
        TextView limits=text("Native rendering: up to 120 s and 64 clips, 720p / 30 fps, SDR AVC + 48 kHz AAC. Imported projects retain all portable data; incompatible rendering is blocked, never silently reduced.",12,MUTED,false);limits.setPadding(dp(3),dp(9),dp(3),dp(9));inspector.addView(limits);
        previewNote.setText(missing(asset)?"This original is missing":"Original-media preview • selected trim, approximate seek");
    }
    private void showProjects(){
        if(!ensure())return;run("Loading private projects",()->new JSONArray(store.list()),all->{
            projects=all;String[] names=new String[all.length()+1];names[0]="+ Create a new project";for(int i=0;i<all.length();i++)names[i+1]=all.getJSONObject(i).getString("title");
            new AlertDialog.Builder(this).setTitle("Private projects").setItems(names,(dlg,n)->{if(n==0)createProject();else{JSONObject item=all.optJSONObject(n-1);switchProject(item.optString("id"));}}).setNeutralButton("Experimental editor",(d,n)->startActivity(new Intent(this,HighProfileLabActivity.class))).setNegativeButton("Close",null).show();
        });
    }
    private void createProject(){EditText name=new EditText(this);name.setText("Untitled Cut");name.setSingleLine(true);new AlertDialog.Builder(this).setTitle("New project").setView(name).setPositiveButton("Create",(d,w)->{String chosen=name.getText().toString();run("Creating project",()->{String id=store.create(chosen);Project next=store.open(id);JSONObject state=new JSONObject(next.state());project=next;return state;},this::opened);}).setNegativeButton("Cancel",null).show();}
    private void switchProject(String id){run("Reopening project",()->{Project next=store.open(id);JSONObject result=new JSONObject(next.state());project=next;return result;},this::opened);}
    private void opened(JSONObject next){state=next;selected=0;getPreferences(MODE_PRIVATE).edit().putString("workspace",next.optString("id")).apply();render();notice("Private project saved");}
    private void pickVideo(){if(!ensure())return;if(project==null){createProject();return;}if(state!=null&&state.optBoolean("imported")){notice("Imported portable originals are fixed; create a new project to add footage.");return;}choose(PICK_VIDEO);}
    private void choose(int code){if(!ensure())return;Intent i=new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType(code==PICK_VIDEO?"video/mp4":"*/*");try{startActivityForResult(i,code);}catch(ActivityNotFoundException e){showError(e);}}
    private String name(Uri uri){
        try(Cursor c=getContentResolver().query(uri,new String[]{OpenableColumns.DISPLAY_NAME},null,null,null)){if(c!=null&&c.moveToFirst()){String n=c.getString(0);if(n!=null)return n;}}catch(Exception ignored){}return "Selected media";
    }
    private void selectedToStage(Uri uri,File path,long bound)throws Exception{
        try(InputStream in=getContentResolver().openInputStream(uri);FileOutputStream out=new FileOutputStream(path)){
            if(in==null)throw new IOException("Android did not grant access to the selected file.");byte[] b=new byte[131072];long n=0;for(int r;(r=in.read(b))!=-1;){NativeMedia.check(cancel);if(r==0)continue;n+=r;if(n>bound)throw new IOException("Selected file exceeds the configured size limit.");if(path.getUsableSpace()<(128L<<20))throw new IOException("Not enough private free space for a safe copy.");out.write(b,0,r);}if(n<1)throw new IOException("Empty selection.");out.getFD().sync();
        }
    }
    @Override protected void onActivityResult(int request,int result,Intent data){super.onActivityResult(request,result,data);if(result!=RESULT_OK||data==null||data.getData()==null)return;Uri uri=data.getData();if(!"content".equals(uri.getScheme())){notice("Use Android Files to authorize a local content document.");return;}
        if(request==PICK_VIDEO&&project!=null){run("Copying and decoding selected video",()->{
            String stage=store.makeStage(false);try{String label=name(uri);selectedToStage(uri,new File(stage),NativeMedia.MAX_FILE);JSONObject proof=NativeMedia.probe(new File(stage),"",null,cancel);NativeMedia.check(cancel);project.addVideo(stage,label,proof.toString());return new JSONObject(project.state());}finally{store.removeStage(stage);}
        },s->{state=s;selected=clips().length()-1;render();notice("Original copied, decoded and autosaved");});}
        else if(request==PICK_BUNDLE){run("Verifying selected portable bundle",()->{
            String stage=store.makeStage(false);try{selectedToStage(uri,new File(stage),512L<<20);NativeMedia.check(cancel);String id=store.importPackage(stage);Project next=store.open(id);JSONObject st=new JSONObject(next.state());project=next;return st;}finally{store.removeStage(stage);}
        },this::opened);}
        else if(request==SAVE&&pendingSave!=null){final String p=pendingSave, expected=pendingDigest;run("Writing to the location you chose",()->{
            if(expected==null||!expected.equals(store.stageDigest(p)))throw new IOException("Private verified export changed; refusing to copy it.");
            try(FileInputStream in=new FileInputStream(p);OutputStream out=getContentResolver().openOutputStream(uri,"w")){
                if(out==null)throw new IOException("Save provider is unavailable. The verified private file is retained.");byte[] b=new byte[131072];for(int n;(n=in.read(b))!=-1;){NativeMedia.check(cancel);if(n>0)out.write(b,0,n);}out.flush();
            }
            MessageDigest h=MessageDigest.getInstance("SHA-256");long count=0;
            try(InputStream in=getContentResolver().openInputStream(uri)){if(in==null)throw new IOException("Destination could not be verified. Private output is retained.");byte[] b=new byte[131072];for(int n;(n=in.read(b))!=-1;){NativeMedia.check(cancel);if(n>0){count+=n;if(count>new File(p).length())throw new IOException("Destination length changed.");h.update(b,0,n);}}}
            StringBuilder hex=new StringBuilder();for(byte b:h.digest())hex.append(String.format(Locale.US,"%02x",b&255));
            if(count!=new File(p).length()||!expected.equals(hex.toString()))throw new IOException("Destination readback did not match the verified export. Private output is retained.");
            store.removeStage(p);getPreferences(MODE_PRIVATE).edit().remove("pending").remove("pending_digest").remove("pending_video").commit();return true;
        },ok->{pendingSave=null;pendingDigest=null;saveBtn.setVisibility(View.GONE);notice("Export saved and readback verified.");});}
    }
    interface Edit{void doEdit(Project p)throws Exception;}
    private void change(Edit edit){if(!ensure()||project==null)return;run("Saving edit",()->{edit.doEdit(project);return new JSONObject(project.state());},s->{state=s;render();notice("Edit autosaved");});}
    private EditText integer(String val){EditText e=new EditText(this);e.setInputType(android.text.InputType.TYPE_CLASS_NUMBER);e.setText(val);e.setSelectAllOnFocus(true);return e;}
    private void frameDialog(boolean split,long a,long b,long max,String id){
        if(!ensure())return;LinearLayout form=new LinearLayout(this);form.setOrientation(LinearLayout.VERTICAL);form.setPadding(dp(18),dp(8),dp(18),dp(8));form.addView(text(split?"Split at source frame":"Start and exclusive end frame (30 fps)",13,MUTED,false));EditText start=integer(Long.toString(split?a+(b-a)/2:a)),end=integer(Long.toString(b));form.addView(start);if(!split)form.addView(end);form.addView(text("Source has "+max+" frames. Existing length "+(b-a)+".",12,MUTED,false));AlertDialog dialog=new AlertDialog.Builder(this).setTitle(split?"Split clip":"Trim clip").setView(form).setPositiveButton("Apply",null).setNegativeButton("Cancel",null).create();dialog.setOnShowListener(x->dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(view->{try{long first=Long.parseLong(start.getText().toString()),last=split?b:Long.parseLong(end.getText().toString());if(split?(first<=a||first>=b):(first<0||last<=first||last>max))throw new NumberFormatException();dialog.dismiss();if(split)change(p->p.split(id,first));else change(p->p.trim(id,first,last));}catch(NumberFormatException e){start.setError("Use valid source frame bounds");}}));dialog.show();
    }
    private void gainDialog(JSONObject c){if(!ensure())return;SeekBar slider=new SeekBar(this);slider.setMax(72);slider.setProgress((c.optInt("gainMilliDb")+60000)/1000);new AlertDialog.Builder(this).setTitle("Original audio gain: −60 to +12 dB").setView(slider).setPositiveButton("Apply",(d,w)->change(p->p.audio(c.optString("id"),c.optBoolean("muted"),slider.getProgress()*1000-60000))).setNegativeButton("Cancel",null).show();}
    private void stopPreview(){previewGeneration++;isPlaying=false;playing=null;if(player!=null)try{player.stopPlayback();}catch(Exception ignored){}}
    private void preview(){
        JSONObject c=selectedClip();if(!ensure()||c==null||missing(c.optString("assetId")))return;
        String id=c.optString("assetId");long first=Math.round(seconds(c.optJSONObject("start"))*1000),end=Math.round(seconds(c.optJSONObject("end"))*1000);
        float gain=(float)(c.optBoolean("muted")?0:Math.min(1,Math.pow(10,c.optInt("gainMilliDb",0)/20000.0)));
        run("Opening verified private original",()->project.original(id),path->{
            final int generation=++previewGeneration;previewEndMs=end;
            player.setOnPreparedListener(mp->{if(dead||generation!=previewGeneration)return;playing=mp;mp.setVolume(gain,gain);
                mp.setOnSeekCompleteListener(checked->{if(checked==playing&&generation==previewGeneration){player.start();isPlaying=true;monitorPreview(generation);}});
                if(first<=0){player.start();isPlaying=true;monitorPreview(generation);}else mp.seekTo(first,MediaPlayer.SEEK_CLOSEST);
            });
            player.setOnErrorListener((mp,a,b)->{if(generation==previewGeneration){stopPreview();notice("This device cannot preview the selected original.");}return true;});
            player.setOnCompletionListener(mp->{if(generation==previewGeneration)stopPreview();});
            player.setVideoPath(path);previewNote.setText("Playing selected original • seek boundaries approximated"+(c.optInt("gainMilliDb")>0?" • preview gain capped at 0 dB":""));notice("Previewing original media");
        });
    }
    private void monitorPreview(int generation){main.postDelayed(()->{if(dead||generation!=previewGeneration||!isPlaying)return;try{if(player.getCurrentPosition()>=previewEndMs){stopPreview();notice("Selection playback finished");}else monitorPreview(generation);}catch(Exception e){stopPreview();}},20);}
    private void cleanupWork(){
        File[] dirs=getNoBackupFilesDir().listFiles();if(dirs==null)return;
        for(File dir:dirs){if(!dir.isDirectory()||!dir.getName().matches("CUT-work-[0-9a-f-]{36}"))continue;try{if(!dir.getCanonicalFile().equals(dir.getAbsoluteFile()))continue;}catch(IOException e){continue;}
            File[] entries=dir.listFiles();if(entries==null)continue;
            for(File f:entries)if(f.isFile()&&(f.getName().matches("[0-9a-f-]{36}\\.pcm")||Arrays.asList("video.mp4","audio.mp4","expected.pcm","decoded.pcm").contains(f.getName())))f.delete();
            dir.delete();
        }
    }
    private String[] rememberExport(String path,boolean video)throws Exception{
        String digest=store.stageDigest(path);
        if(!getPreferences(MODE_PRIVATE).edit().putString("pending",path).putString("pending_digest",digest).putBoolean("pending_video",video).commit())throw new IOException("Could not save private recovery record.");
        return new String[]{path,digest};
    }
    private void pending(String[] saved,boolean video){pendingSave=saved[0];pendingDigest=saved[1];pendingVideo=video;saveBtn.setVisibility(View.VISIBLE);notice("Verified output ready; choose a destination.");savePending();}
    private void saveOptions(){if(!ensure()||pendingSave==null)return;new AlertDialog.Builder(this).setTitle("Verified private output").setMessage("Save the verified copy to a location you choose, or discard this disposable private copy. Originals and projects are unchanged.").setPositiveButton("Save",(d,w)->savePending()).setNeutralButton("Discard",(d,w)->{String p=pendingSave;run("Discarding disposable copy",()->{store.removeStage(p);getPreferences(MODE_PRIVATE).edit().remove("pending").remove("pending_digest").remove("pending_video").commit();return true;},ok->{pendingSave=null;pendingDigest=null;saveBtn.setVisibility(View.GONE);notice("Disposable copy discarded.");});}).setNegativeButton("Keep",null).show();}
    private void pack(){if(!ensure()||project==null)return;if(pendingSave!=null){savePending();return;}run("Packing verified portable project",()->{String output=store.makeStage(true);try{project.pack(output);return rememberExport(output,false);}catch(Exception e){store.removeStage(output);throw e;}},p->pending(p,false));}
    private void export(){
        if(!ensure()||project==null)return;if(pendingSave!=null){savePending();return;}if(clips()==null||clips().length()==0){notice("Add a clip before rendering.");return;}
        new AlertDialog.Builder(this).setTitle("Render a new MP4").setMessage("CUT will use your selected originals and native codecs offline. It encodes 720p30 AVC + AAC, then independently decodes every output frame and checks aligned decoded audio. The native profile rejects unsupported source clocks, missing originals, voiceover, or unqualified codecs; no edit is silently dropped.").setPositiveButton("Render",(d,w)->run("Qualifying selected originals",()->{
            String output=store.makeStage(true);File temp=new File(getNoBackupFilesDir(),"CUT-work-"+UUID.randomUUID());if(getNoBackupFilesDir().getUsableSpace()<(384L<<20))throw new IOException("Native render requires at least 384 MiB free private storage.");if(!temp.mkdir())throw new IOException("Private temporary folder unavailable.");boolean keep=false;
            try{JSONObject plan=new JSONObject(project.plan());JSONArray segments=plan.getJSONArray("segments");Map<String,NativeMedia.Original> originals=new LinkedHashMap<>();JSONArray proof=new JSONArray();
                for(int i=0;i<segments.length();i++){NativeMedia.check(cancel);String id=segments.getJSONObject(i).getString("assetId");if(originals.containsKey(id))continue;File orig=new File(project.original(id));File pcm=new File(temp,id+".pcm");
                    tick("Decoding original "+(originals.size()+1));JSONObject metadata=NativeMedia.probe(orig,id,pcm,cancel);originals.put(id,new NativeMedia.Original(orig,pcm,metadata));proof.put(metadata);
                }
                JSONObject admitted=new JSONObject(project.admit(proof.toString()));JSONObject actual=admitted.getJSONObject("plan");NativeMedia.Counts verified=NativeMedia.export(actual,originals,temp,new File(output),cancel,this::tick);
                project.verifyOutput(admitted.getString("revision"),verified.frames,verified.samples);String[] saved=rememberExport(output,true);keep=true;return saved;
            }finally{File[] entries=temp.listFiles();if(entries!=null)for(File f:entries)if(f.isFile())f.delete();temp.delete();if(!keep)store.removeStage(output);}
        },p->pending(p,true))).setNegativeButton("Cancel",null).show();
    }
    private void tick(String s){main.post(()->{if(!dead&&busy)notice(s);});}
    private void savePending(){if(!ensure()||pendingSave==null)return;Intent i=new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType(pendingVideo?"video/mp4":"application/octet-stream").putExtra(Intent.EXTRA_TITLE,pendingVideo?"CUT-export.mp4":"CUT-project.g6project");try{startActivityForResult(i,SAVE);}catch(ActivityNotFoundException e){showError(e);}}
}
