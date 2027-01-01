package org.geminert6.cut;

import android.content.Context;
import android.graphics.Rect;
import android.media.AudioAttributes;
import android.media.MediaPlayer;
import android.os.Handler;
import android.os.Looper;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.View;
import android.widget.TextView;
import java.util.concurrent.Executor;
import java.util.concurrent.atomic.AtomicBoolean;

/** Explicit bounded private playback, not a renderer or live edit monitor.
 * Main-thread player/UI; serialized private IO opens/rechecks the lease.
 * MediaPlayer receives only the checked read-only file descriptor. */
final class PairedReviewPlayer implements SurfaceHolder.Callback {
    static final String READY="Review stopped · choose a source or verified render.";
    static final String ORIGINAL="Original playback",VERIFIED="Verified render playback";
    static final class AspectSurface extends SurfaceView{
        AspectSurface(Context c){super(c);}
        @Override protected void onMeasure(int w,int h){
            int width=MeasureSpec.getSize(w);
            if(width<1){super.onMeasure(w,h);return;}
            setMeasuredDimension(width,Math.max(1,width*9/16));
        }
    }
    interface Factory{LookEditorStore.ReviewLease open(AtomicBoolean stop)throws Exception;}
    private final Handler main=new Handler(Looper.getMainLooper());
    private final SurfaceView picture;
    private final SurfaceHolder surface;
    private final TextView status,cover;
    private final Executor io;
    private final Runnable changed;
    private ReviewLeaseTicket<LookEditorStore.ReviewLease> ticket;
    private AtomicBoolean cancel;
    private MediaPlayer player;
    private LookEditorStore.ReviewLease lease;
    private boolean active,foreground,closed,visibleFrame,advanced;
    private long epoch;
    private int lastPosition;
    private String label="";
    PairedReviewPlayer(SurfaceView view,TextView line,TextView idleCover,Executor executor,Runnable notify){
        if(!HighProfileQaBuild.COLOR_PILOT)throw new IllegalStateException("Separate Color Pilot required");
        picture=view;surface=view.getHolder();status=line;cover=idleCover;io=executor;changed=notify;
        status.setText(READY);cover.setVisibility(View.VISIBLE);surface.addCallback(this);
    }
    boolean active(){return active;}
    boolean canStart(){return !closed&&foreground&&!active&&surface.getSurface()!=null&&surface.getSurface().isValid();}
    void foreground(boolean value){foreground=value;if(!value)clear();else changed.run();}
    void start(boolean verified,Factory source){
        if(!canStart())return;
        picture.requestRectangleOnScreen(new Rect(0,0,picture.getWidth(),picture.getHeight()),true);
        active=true;visibleFrame=false;advanced=false;lastPosition=-1;label=verified?VERIFIED:ORIGINAL;
        long generation=++epoch;
        ReviewLeaseTicket<LookEditorStore.ReviewLease> request=new ReviewLeaseTicket<>();
        AtomicBoolean stop=new AtomicBoolean(false);ticket=request;cancel=stop;
        status.setText(label+": checking private copy…");changed.run();
        main.postDelayed(()->{if(current(generation))end("Playback stopped safely · timeout.");},30000);
        try{
            io.execute(()->{
                try{
                    LookEditorStore.ReviewLease value=source.open(stop);
                    if(!request.offer(value))return;
                    if(!main.post(()->accept(generation,request)))request.revoke();
                }catch(Exception failure){
                    try{request.revoke();}catch(Exception ignored){}
                    main.post(()->{if(current(generation))end("Playback stopped safely · private media unavailable.");});
                }
            });
        }catch(RuntimeException failure){end("Playback stopped safely · review unavailable.");}
    }
    private boolean current(long generation){return active&&!closed&&foreground&&generation==epoch;}
    private boolean current(long generation,MediaPlayer p){return current(generation)&&player==p;}
    private void accept(long generation,ReviewLeaseTicket<LookEditorStore.ReviewLease> request){
        if(!current(generation)||request!=ticket||!surface.getSurface().isValid()){
            try{request.revoke();}catch(Exception ignored){}
            if(current(generation))end("Playback stopped safely · review surface unavailable.");
            return;
        }
        lease=request.take();
        if(lease==null){end("Playback stopped safely · private media unavailable.");return;}
        try{
            lease.check();MediaPlayer p=new MediaPlayer();player=p;
            p.setAudioAttributes(new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA)
                .setContentType(AudioAttributes.CONTENT_TYPE_MOVIE).build());
            p.setDisplay(surface);p.setDataSource(lease.descriptor(),0,lease.bytes);
            p.setLooping(false);
            p.setOnPreparedListener(value->{
                if(!current(generation,value))return;
                try{
                    int video=0,audio=0;
                    for(MediaPlayer.TrackInfo t:value.getTrackInfo()){
                        if(t.getTrackType()==MediaPlayer.TrackInfo.MEDIA_TRACK_TYPE_VIDEO)video++;
                        if(t.getTrackType()==MediaPlayer.TrackInfo.MEDIA_TRACK_TYPE_AUDIO)audio++;
                    }
                    int duration=value.getDuration();
                    long expectedDuration=(lease.frames*1000+15)/30;
                    if(video!=1||audio!=1||value.getVideoWidth()!=1280||value.getVideoHeight()!=720||duration<=0||Math.abs((long)duration-expectedDuration)>100)
                        throw new IllegalStateException("Review playback profile");
                    lease.check();value.start();status.setText(label+": starting…");poll(generation,value);
                }catch(Exception failure){end("Playback stopped safely · unsupported playback.");}
            });
            p.setOnInfoListener((value,what,extra)->{
                if(current(generation,value)&&what==MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START)visibleFrame=true;
                return false;
            });
            p.setOnErrorListener((value,what,extra)->{
                if(current(generation,value))end("Playback stopped safely · decoder unavailable.");
                return true;
            });
            p.setOnCompletionListener(value->{
                if(current(generation,value))end(visibleFrame&&advanced?label+": completed.":"Playback stopped safely · no playback progress observed.");
            });
            status.setText(label+": preparing…");p.prepareAsync();
        }catch(Exception failure){end("Playback stopped safely · could not prepare review.");}
    }
    private void poll(long generation,MediaPlayer value){
        if(!current(generation,value))return;
        try{
            int now=value.getCurrentPosition();Rect visible=new Rect();
            if(visibleFrame&&picture.isShown()&&picture.getGlobalVisibleRect(visible)&&visible.width()>0&&visible.height()>0
                &&value.isPlaying()&&lastPosition>=0&&now>lastPosition&&now>=100){
                advanced=true;cover.setVisibility(View.GONE);status.setText(label+": advancing.");
            }
            lastPosition=now;
            main.postDelayed(()->poll(generation,value),50);
        }catch(RuntimeException failure){end("Playback stopped safely · review interrupted.");}
    }
    void clear(){end(READY);}
    private void end(String message){
        ++epoch;active=false;cover.setVisibility(View.VISIBLE);
        if(cancel!=null){cancel.set(true);cancel=null;}
        boolean valid=true;
        ReviewLeaseTicket<LookEditorStore.ReviewLease> old=ticket;ticket=null;
        if(old!=null)try{old.revoke();}catch(Exception failure){valid=false;}
        // Ticket revocation closes a pending handoff before removing its callback.
        main.removeCallbacksAndMessages(null);
        MediaPlayer p=player;player=null;
        if(p!=null)try{p.release();}catch(RuntimeException failure){valid=false;}
        LookEditorStore.ReviewLease opened=lease;lease=null;
        if(opened!=null)try{opened.close();}catch(Exception failure){valid=false;}
        visibleFrame=false;advanced=false;lastPosition=-1;
        status.setText(valid?message:"Playback stopped safely · private identity changed.");
        changed.run();
    }
    void destroy(){if(closed)return;closed=true;foreground=false;clear();surface.removeCallback(this);}
    @Override public void surfaceCreated(SurfaceHolder holder){changed.run();}
    @Override public void surfaceChanged(SurfaceHolder holder,int format,int width,int height){changed.run();}
    @Override public void surfaceDestroyed(SurfaceHolder holder){clear();}
}
