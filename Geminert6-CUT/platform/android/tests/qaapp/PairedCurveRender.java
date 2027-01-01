package org.geminert6.cut;

import android.content.Context;
import cutnative.HighPairProject;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.concurrent.atomic.AtomicBoolean;

/** App-side 1D effect recipe for the separate QA/Color Pilot build only.
 * No direct URI, external saved file or automatic apply. A successful result
 * is an app-private stage with source edit and exact look identities. */
final class PairedCurveRender {
    private final SoftwareCurve1D curve;
    final String curveSha;
    private PairedCurveRender(SoftwareCurve1D curve,String sha){this.curve=curve;curveSha=sha;}
    static String hash(byte[] data)throws Exception{
        final char[] digits="0123456789abcdef".toCharArray();byte[] h=MessageDigest.getInstance("SHA-256").digest(data);
        char[] out=new char[h.length*2];for(int i=0;i<h.length;i++){out[2*i]=digits[(h[i]&255)>>>4];out[2*i+1]=digits[h[i]&15];}
        return new String(out);
    }
    static PairedCurveRender parse(byte[] raw)throws Exception{
        if((!HighProfileQaBuild.PAIRED_LOOK_QA&&!HighProfileQaBuild.COLOR_PILOT)||raw==null||raw.length<1||raw.length>SoftwareCurve1D.LENGTH_LIMIT)throw new IOException("Curve fixture build or byte limit");
        byte[] sealed=raw.clone();final SoftwareCurve1D c=HighProfileQaBuild.COLOR_PILOT?SoftwareCurve1D.parsePilot(sealed):SoftwareCurve1D.parse(sealed);
        return new PairedCurveRender(c,hash(sealed));
    }
    String recipeRevision(String base)throws Exception{
        if(base==null||!base.matches("[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"))throw new IOException("Invalid paired revision");
        return hash(("CUT/paired-rgb1d-rec709/v1\n"+base+"\n"+curveSha+"\n").getBytes(StandardCharsets.US_ASCII));
    }
    String editableRevision(String base,int percent,String editNonce)throws Exception {
        if(percent!=0&&percent!=50&&percent!=100 || editNonce==null||!editNonce.matches("[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"))
            throw new IOException("Invalid typed curve edit");
        return hash(("CUT/paired-rgb1d-strength/v1\n"+recipeRevision(base)+"\n"+percent+"\n"+editNonce+"\n").getBytes(StandardCharsets.US_ASCII));
    }
    Result renderEditable(Context c,HighPairProject p,String base,int percent,String nonce,AtomicBoolean stop)throws Exception {
        if(!HighProfileQaBuild.PAIRED_LOOK_EDITOR_QA&&!HighProfileQaBuild.COLOR_PILOT)throw new IOException("Dedicated look editing QA build required");
        String id=editableRevision(base,percent,nonce);
        SoftwareCurve1D mapped=curve.atStrength(percent);
        HighPairNative.Output media=HighPairNative.renderLookFixtureForQa(c,p,base,stop,frame->mapped.grade(frame,1280,720));
        return new Result(media,curveSha,id);
    }
    static final class Result{
        final HighPairNative.Output media;final String curveSha,recipeRevision;
        Result(HighPairNative.Output media,String curve,String rev){this.media=media;this.curveSha=curve;recipeRevision=rev;}
    }
    Result render(Context c,HighPairProject p,String base,AtomicBoolean stop)throws Exception{
        String id=recipeRevision(base);
        HighPairNative.Output media=HighPairNative.renderLookFixtureForQa(c,p,base,stop,frame->curve.grade(frame,1280,720));
        return new Result(media,curveSha,id);
    }
}
