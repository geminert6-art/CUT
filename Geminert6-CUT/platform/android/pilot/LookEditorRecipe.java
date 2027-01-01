package org.geminert6.cut;

import android.content.Context;
import cutnative.HighPairProject;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicBoolean;

/** Candidate-only recipe adapter. Exact single kind is chosen by the header;
 * a malformed or mixed cube is refused, never tried in an alternate engine. */
final class LookEditorRecipe {
    static final int BYTE_LIMIT=SoftwareCube3D.BYTE_LIMIT,ENCODED_LIMIT=4*((BYTE_LIMIT+2)/3),JSON_LIMIT=ENCODED_LIMIT+4096;
    final String curveSha,kind;
    private final byte[] raw;
    private final PairedCurveRender one;
    private LookEditorRecipe(byte[] data,String type,String digest,PairedCurveRender r){raw=data;kind=type;curveSha=digest;one=r;}
    static LookEditorRecipe parse(byte[] content)throws Exception{
        if(!HighProfileQaBuild.COLOR_PILOT)throw new IOException("Dedicated Color Pilot build required");
        if(content==null||content.length<1||content.length>BYTE_LIMIT)throw new IOException("Curve byte bounds");
        byte[] sealed=content.clone();String type=PilotCubeKind.documentKind(sealed);
        if("1D".equals(type)){
            PairedCurveRender one=PairedCurveRender.parse(sealed);
            return new LookEditorRecipe(sealed,type,one.curveSha,one);
        }
        Cube3DRender cube=Cube3DRender.parse(sealed,100);
        return new LookEditorRecipe(sealed,type,cube.cubeSha,null);
    }
    private static void nonce(String n)throws IOException{
        if(n==null||!n.matches("[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"))
            throw new IOException("Invalid grade revision");
    }
    String editableRevision(String base,int percent,String n)throws Exception{
        nonce(n);if(one!=null)return one.editableRevision(base,percent,n);
        Cube3DRender impl=Cube3DRender.parse(raw,percent);
        return Cube3DRender.sha(("CUT/paired-rgb3d-rec709/trilinear-editable/v1\n"+impl.recipe(base)+"\n"+n+"\n").getBytes(StandardCharsets.US_ASCII));
    }
    static final class Result{
        final HighPairNative.Output media;final String recipeRevision,curveSha;
        Result(HighPairNative.Output media,String rev,String hash){this.media=media;recipeRevision=rev;curveSha=hash;}
    }
    Result renderEditable(Context c,HighPairProject p,String base,int percent,String n,AtomicBoolean stop)throws Exception{
        if(!HighProfileQaBuild.COLOR_PILOT)throw new IOException("Dedicated Color Pilot build required");
        String rev=editableRevision(base,percent,n);
        if(one!=null){
            PairedCurveRender.Result r=one.renderEditable(c,p,base,percent,n,stop);
            if(!rev.equals(r.recipeRevision)||!curveSha.equals(r.curveSha)){
                PairEditorFiles.removeGenerated(c.getNoBackupFilesDir().getCanonicalFile(),r.media.file);throw new IOException("1D grade recipe mismatch");
            }
            return new Result(r.media,rev,r.curveSha);
        }
        Cube3DRender impl=Cube3DRender.parse(raw,percent);String core=impl.recipe(base);
        Cube3DRender.Result r=impl.render(c,p,base,stop);
        if(!core.equals(r.recipe)||!curveSha.equals(r.cubeSha)||percent!=r.strength){
            PairEditorFiles.removeGenerated(c.getNoBackupFilesDir().getCanonicalFile(),r.media.file);throw new IOException("3D grade recipe mismatch");
        }
        return new Result(r.media,rev,r.cubeSha);
    }
}
