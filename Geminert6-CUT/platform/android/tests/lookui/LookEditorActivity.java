package org.geminert6.cut;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.graphics.Typeface;
import android.net.Uri;
import android.os.*;
import android.view.*;
import android.widget.*;
import cutnative.HighPairProject;
import org.json.JSONObject;
import java.util.Arrays;
import java.util.concurrent.Executors;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.atomic.AtomicBoolean;

/** Dedicated disposable fixed-range QA interface. No live preview, normal editor, or hardware route. */
public final class LookEditorActivity extends Activity {
    static final int SOURCE=180,LUT=181,SAVE=182,LUT3=183;
    private static final ExecutorService IO=Executors.newSingleThreadExecutor();
    private static final boolean CUBE=HighProfileQaBuild.PAIRED_CUBE3D_EDITOR_QA,PILOT=HighProfileQaBuild.COLOR_PILOT;
    private static final String LOOK_NAME=CUBE?"3D":"1D";
    private final Handler handler=new Handler(Looper.getMainLooper());private final AtomicBoolean stop=new AtomicBoolean();
    private CancellationSignal documentStop=new CancellationSignal();
    private boolean ready,busy,dead,stale;private int waiting,strength=50;
    private LookEditorStore store;private HighPairProject project;private LookEditorStore.Edit committed;
    private byte[] draft;private String draftKind;private JSONObject output;
    private LinearLayout body;private TextView status,selection,recipe,amount;
    private Button enter,source,pick,pick3,zero,half,full,apply,render,save,discard,cancel;
    private AlertDialog discardDialog;
    private PairedReviewPlayer review;
    private Button reviewSource,reviewOutput,reviewStop;
    interface Task<T>{T run()throws Exception;}interface Result<T>{void use(T r)throws Exception;}
    private <T> void work(String stage,Task<T> task,Result<T> result){
        if(dead||busy)return;if(review!=null)review.clear();busy=true;stop.set(false);documentStop=new CancellationSignal();status.setText(stage);sync();
        IO.execute(()->{try{T value=task.run();handler.post(()->{if(dead)return;busy=false;
            try{result.use(value);}catch(Exception e){error(e);}sync();});}
            catch(Exception e){handler.post(()->{if(dead)return;busy=false;error(e);sync();});}});
    }
    private void error(Exception e){
        String m=e.getMessage();if(m==null||m.isEmpty())m="Operation did not complete";m=m.replace('\n',' ').replace('\r',' ');
        status.setText("Stopped: "+m.substring(0,Math.min(190,m.length())));
    }
    private int px(int n){return Math.round(n*getResources().getDisplayMetrics().density);}
    private TextView label(String value,String tag,int size,int col){
        TextView t=new TextView(this);t.setText(value);t.setTextSize(size);t.setTextColor(col);t.setPadding(0,px(6),0,px(6));t.setTag(tag);body.addView(t);return t;
    }
    private Button button(String title,String tag,Runnable action){
        Button b=new Button(this);b.setAllCaps(false);b.setText(title);b.setTag(tag);b.setContentDescription(title);b.setOnClickListener(v->action.run());body.addView(b);return b;
    }
    @Override protected void onCreate(Bundle state){super.onCreate(state);if(!HighProfileQaBuild.PAIRED_LOOK_EDITOR_QA&&!PILOT){finish();return;}
        ScrollView scroll=new ScrollView(this);scroll.setFillViewport(true);scroll.setBackgroundColor(0xff161816);body=new LinearLayout(this);body.setPadding(px(24),px(16),px(24),px(24));
        body.setOrientation(LinearLayout.VERTICAL);scroll.addView(body);setContentView(scroll);
        label("CUT  /  COLOR LAB","brand",12,0xffffcf86).setLetterSpacing(.19f);
        label("Color & tone","title",30,0xfff4f4ef).setTypeface(Typeface.DEFAULT,Typeface.BOLD);
        label("SOFTWARE ONLY · API 34 x86_64 · 720p30","lane",14,0xffffcf86);
        label(PILOT?"Separate nonproduction Color Pilot. API 34 x86_64 software emulator only; actual ARM64 phones/hardware are not qualified. One local 96-frame MP4 (up to 96 MiB), AVC Rec.709 SDR limited range + 48 kHz AAC stereo, fixed [8,48) trim. Local system Files/Downloads and seekable documents only. Choose 1D (2–256 rows, 32 KiB) or 3D .cube (edge 2–17, 512 KiB, trilinear); exact unit domain. No mixed/HDR LUT, live monitor, arbitrary source range or hardware fallback.":
            CUBE?"Disposable paired editing test. Select one 96-frame Rec.709 AVC + AAC stereo source, linked range [8,48), and a unit-domain 3D RGB .cube (edge 2–17, trilinear). No mixed/1D/alternate-domain LUT, arbitrary source size, live monitor or hardware fallback.":
            "Disposable paired editing test. Select one 96-frame Rec.709 AVC + AAC stereo source, linked range [8,48), and a unit-domain 1D RGB .cube (2–256 rows). No arbitrary source size, 3D LUT, live monitor or hardware fallback.","limits",14,0xffc3c5ba);
        enter=button(PILOT?"Enter isolated software Color Pilot":"Enter software look lab","enter",this::activate);
        source=button("Open local MP4 · fixed linked trim…","source",()->picker(SOURCE));
        selection=label("No source","selection",16,0xfff4f4ef);
        if(PILOT){
            label("Review media","review-title",18,0xfff4f4ef).setTypeface(Typeface.DEFAULT,Typeface.BOLD);
            label("Original plays the full ungraded source. A verified render plays the actual saved edit. No live grade or precise seeking.","review-hint",13,0xffc3c5ba);
            PairedReviewPlayer.AspectSurface view=new PairedReviewPlayer.AspectSurface(this);
            view.setTag("review-surface");view.setContentDescription("Private media review picture");
            FrameLayout viewport=new FrameLayout(this);
            body.addView(viewport,new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT,ViewGroup.LayoutParams.WRAP_CONTENT));
            viewport.addView(view,new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT,ViewGroup.LayoutParams.WRAP_CONTENT));
            TextView cover=new TextView(this);cover.setTag("review-cover");cover.setText("PRIVATE REVIEW");cover.setGravity(Gravity.CENTER);
            cover.setTextSize(12);cover.setLetterSpacing(.13f);cover.setTextColor(0xff8d9185);cover.setBackgroundColor(0xff101210);
            viewport.addView(cover,new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT,ViewGroup.LayoutParams.MATCH_PARENT));
            TextView reviewStatus=label(PairedReviewPlayer.READY,"review-status",14,0xffffcf86);
            reviewStatus.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
            reviewSource=button("Play full original","review-source",()->startReview(false));
            reviewOutput=button("Play verified render","review-output",()->startReview(true));
            reviewStop=button("Stop review","review-stop",()->review.clear());
            review=new PairedReviewPlayer(view,reviewStatus,cover,IO,this::sync);
        }
        pick=button("Select local "+(PILOT?"1D":LOOK_NAME)+" .cube…","curve",()->picker(LUT));
        if(PILOT)pick3=button("Select local 3D .cube…","curve3",()->picker(LUT3));
        recipe=label("No curve selected","recipe",15,0xffc3c5ba);
        label("Strength","amount-title",18,0xfff4f4ef);
        zero=button("0% · Original","zero",()->change(0));half=button("50% · Blend","half",()->change(50));full=button("100% · Full curve","full",()->change(100));
        amount=label("50%","amount",14,0xffffcf86);apply=button("Apply and save grade","apply",this::apply);
        render=button("Render and verify both tracks","render",this::render);
        save=button("Save verified MP4 as new file…","save",()->picker(SAVE));
        discard=button("Discard rendered copy…","discard",this::discard);
        cancel=button("Cancel operation","cancel",()->{stop.set(true);documentStop.cancel();status.setText("Cancelling; already committed changes remain.");});
        status=label(PILOT?"Opt in to this separate pilot. Nothing is selected or granted automatically.":"Opt in to this test-only lab.","status",15,0xffffcf86);status.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);sync();
    }
    private void activate(){
        work("Checking isolated software scope…",()->{
            LookEditorStore s=new LookEditorStore(this);HighPairProject p=s.current();LookEditorStore.Edit e=p==null?null:s.edit(p);JSONObject r=s.receipt();
            boolean outdated=false;
            if(r!=null){LookEditorStore.need(p!=null);JSONObject pair=LookEditorStore.pair(r);
                PairEditorFiles.verifyBytes(s.root,pair,stop);
                outdated=e==null||!e.token.equals(r.getString("token"));
                if(!outdated)s.verify(p,r,stop);
            }return new Object[]{s,p,e,r,outdated};
        },v->{store=(LookEditorStore)v[0];project=(HighPairProject)v[1];committed=(LookEditorStore.Edit)v[2];output=(JSONObject)v[3];stale=(Boolean)v[4];ready=true;restoreFields();
            status.setText(stale?"Recovered stale render. Discard the rendered copy to continue.":output!=null?"Recovered verified grade and both tracks.":committed!=null?"Recovered saved grade and linked trim.":project!=null?"Recovered linked trim. Select a .cube.":"Ready; choose one local MP4.");});
    }
    private void restoreFields(){draft=committed==null?null:committed.raw.clone();draftKind=committed==null?null:committed.recipe.kind;strength=committed==null?50:committed.strength;}
    private void change(int i){if(review!=null)review.clear();strength=i;sync();}
    private boolean dirty(){return draft!=null&&(committed==null||strength!=committed.strength||!Arrays.equals(draft,committed.raw));}
    private void startReview(boolean verified){
        if(review==null||!ready||busy||waiting!=0||dead||!review.canStart()||project==null||(verified&&(output==null||stale)))return;
        final HighPairProject selected=project;final LookEditorStore current=store;
        final String expected=verified?output.toString():null;
        review.start(verified,flag->current.openReview(selected,expected,flag));
    }
    private void sync(){if(status==null)return;boolean baseIdle=!busy&&waiting==0&&!dead,idle=baseIdle&&(review==null||!review.active()),edit=idle&&ready&&project!=null&&output==null;
        if(review!=null){
            reviewSource.setEnabled(baseIdle&&ready&&project!=null&&review.canStart());
            reviewOutput.setEnabled(baseIdle&&ready&&project!=null&&output!=null&&!stale&&review.canStart());
            reviewStop.setEnabled(!dead&&review.active());
        }
        boolean selected=draft!=null;
        enter.setEnabled(idle&&!ready);source.setEnabled(idle&&ready&&project==null&&output==null);pick.setEnabled(edit);if(pick3!=null)pick3.setEnabled(edit);
        zero.setEnabled(edit&&selected);half.setEnabled(edit&&selected);full.setEnabled(edit&&selected);zero.setSelected(strength==0);half.setSelected(strength==50);full.setSelected(strength==100);
        zero.setAlpha(strength==0?1f:.72f);half.setAlpha(strength==50?1f:.72f);full.setAlpha(strength==100?1f:.72f);
        apply.setEnabled(edit&&selected&&dirty());render.setEnabled(edit&&committed!=null&&!dirty());
        save.setEnabled(idle&&ready&&output!=null&&!stale);discard.setEnabled(idle&&ready&&output!=null);cancel.setEnabled(busy);
        selection.setText(project==null?"No source":"[8, 48) · 40 frames · 64,000 stereo sample pairs");
        String visibleKind=PILOT&&draftKind!=null?draftKind:LOOK_NAME;
        recipe.setText(!selected?"No curve selected":committed!=null&&Arrays.equals(committed.raw,draft)?visibleKind+" .cube · "+committed.curveSha.substring(0,12):"Validated local "+visibleKind+" .cube · not yet saved");
        amount.setText(strength+"%"+(selected?(dirty()?" · not applied":" · saved"):""));
    }
    private void picker(int op){
        if(!ready||busy||waiting!=0||dead||(op==SOURCE&&project!=null)||((op==LUT||op==LUT3)&&(project==null||output!=null))||(op==LUT3&&!PILOT)||(op==SAVE&&(output==null||stale)))return;
        if(review!=null)review.clear();
        Intent i=new Intent(op==SAVE?Intent.ACTION_CREATE_DOCUMENT:Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
            .setType(op==LUT||op==LUT3?"*/*":"video/mp4").putExtra(Intent.EXTRA_LOCAL_ONLY,true).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        if(op==SAVE)i.addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION).putExtra(Intent.EXTRA_TITLE,"CUT-graded.mp4");
        waiting=op;sync();try{startActivityForResult(i,op);}catch(Exception e){waiting=0;error(e);sync();}
    }
    @Override protected void onActivityResult(int req,int code,Intent data){
        super.onActivityResult(req,code,data);if(waiting==0||waiting!=req)return;waiting=0;sync();
        if(code!=RESULT_OK||data==null||data.getData()==null){status.setText("Picker cancelled. Existing grade and source unchanged.");return;}
        Uri u=data.getData();if(!"content".equals(u.getScheme())){status.setText("Select a local document.");return;}
        if(req==SOURCE&&project==null)work("Proving picture, original and linked stereo…",()->store.importSource(u,stop,documentStop),p->{project=p;status.setText("Exact linked source imported.");});
        else if((req==LUT||PILOT&&req==LUT3)&&project!=null&&output==null)work("Validating bounded RGB .cube…",()->{
            byte[] selected=store.selectCurve(u,stop,documentStop);
            String kind=PILOT?LookEditorRecipe.parse(selected).kind:LOOK_NAME;
            if(PILOT&&!(req==LUT3?"3D":"1D").equals(kind))
                throw new java.io.IOException("The selected .cube does not match the explicitly chosen LUT type.");
            return new Object[]{selected,kind};
        },v->{draft=(byte[])v[0];draftKind=(String)v[1];status.setText("Validated local "+draftKind+" curve. Apply to save the grade.");});
        else if(req==SAVE&&output!=null&&!stale){JSONObject r=output;work("Writing and reading back a new MP4…",()->{store.publish(project,r,u,stop,documentStop);return true;},
            v->{output=null;stale=false;status.setText("Saved and verified new graded MP4.");});}
    }
    private void apply(){
        if(draft==null||!dirty()||project==null||output!=null)return;byte[] lut=draft.clone();int amount=strength;String token=committed==null?null:committed.token;
        work("Committing the selected grade…",()->store.apply(project,lut,amount,token,stop),e->{committed=e;restoreFields();status.setText("Saved grade: "+e.strength+"%.");});
    }
    private void render(){
        if(committed==null||dirty()||output!=null)return;String token=committed.token;
        work("Rendering exact grade with named software AVC/AAC. Rechecking both tracks…",()->store.render(project,token,stop),r->{output=r;stale=false;status.setText("Verified grade, picture and stereo. Save a new copy or discard.");});
    }
    AlertDialog discardDialogForQa(){return discardDialog;}
    private void discard(){
        JSONObject r=output;if(r==null)return;discardDialog=new AlertDialog.Builder(this).setTitle("Discard only the rendered copy?")
            .setMessage("Keeps the original media, linked trim and latest saved grade.").setNegativeButton("Keep",null)
            .setPositiveButton("Discard render",(d,n)->work("Checking and removing the private rendered copy…",()->{store.discard(r,stop);return true;},x->{output=null;stale=false;status.setText("Rendered copy discarded. Saved grade and source retained.");})).create();
        discardDialog.setOnDismissListener(d->discardDialog=null);discardDialog.show();
    }
    static void awaitIdleForQa()throws Exception{
        // A test teardown never races the serialized source or render writer.
        IO.submit(()->{}).get(90,java.util.concurrent.TimeUnit.SECONDS);
    }
    @Override protected void onResume(){super.onResume();if(review!=null)review.foreground(true);}
    @Override protected void onPause(){if(review!=null)review.foreground(false);super.onPause();}
    @Override public void onConfigurationChanged(android.content.res.Configuration config){super.onConfigurationChanged(config);if(review!=null)review.clear();}
    @Override protected void onDestroy(){dead=true;if(review!=null)review.destroy();stop.set(true);documentStop.cancel();handler.removeCallbacksAndMessages(null);super.onDestroy();}
}
