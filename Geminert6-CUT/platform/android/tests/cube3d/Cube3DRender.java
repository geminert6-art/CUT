package org.geminert6.cut;

import android.content.Context;
import cutnative.HighPairProject;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.concurrent.atomic.AtomicBoolean;

/** Typed 3D recipe for the distinct qualification/Color Pilot lanes.
 * No direct permission, external destination or ordinary render route. */
final class Cube3DRender {
    private final SoftwareCube3D cube;
    final String cubeSha;
    final int strength;
    private Cube3DRender(SoftwareCube3D c,String h,int percent){cube=c;cubeSha=h;strength=percent;}
    static String sha(byte[] b)throws Exception{
        byte[] digest=MessageDigest.getInstance("SHA-256").digest(b);char[] out=new char[digest.length*2];String alphabet="0123456789abcdef";
        for(int i=0;i<digest.length;i++){out[2*i]=alphabet.charAt((digest[i]&255)>>4);out[2*i+1]=alphabet.charAt(digest[i]&15);}
        return new String(out);
    }
    static Cube3DRender parse(byte[] content,int strength)throws Exception{
        if((!HighProfileQaBuild.PAIRED_CUBE3D_QA&&!HighProfileQaBuild.COLOR_PILOT)||content==null||content.length<1||content.length>SoftwareCube3D.BYTE_LIMIT||strength!=0&&strength!=50&&strength!=100)
            throw new IOException("Separate 3D QA fixture and typed strength required");
        byte[] stable=content.clone();return new Cube3DRender(SoftwareCube3D.parse(stable),sha(stable),strength);
    }
    String recipe(String sourceRevision)throws Exception{
        if(sourceRevision==null||!sourceRevision.matches("[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"))
            throw new IOException("Invalid paired source revision");
        return sha(("CUT/paired-rgb3d-rec709/trilinear/v1\n"+sourceRevision+"\n"+cubeSha+"\n"+strength+"\n").getBytes(StandardCharsets.US_ASCII));
    }
    static final class Result{
        final HighPairNative.Output media;final String recipe,cubeSha;final int strength;
        Result(HighPairNative.Output media,String recipe,String hash,int n){this.media=media;this.recipe=recipe;cubeSha=hash;strength=n;}
    }
    Result render(Context c,HighPairProject p,String sourceRevision,AtomicBoolean stop)throws Exception{
        if(!HighProfileQaBuild.PAIRED_CUBE3D_QA&&!HighProfileQaBuild.COLOR_PILOT)throw new IOException("Separate 3D QA fixture build required");
        String recipe=recipe(sourceRevision);
        HighPairNative.Output out=HighPairNative.renderLookFixtureForQa(c,p,sourceRevision,stop,packed->cube.grade(packed,1280,720,strength));
        return new Result(out,recipe,cubeSha,strength);
    }
}
