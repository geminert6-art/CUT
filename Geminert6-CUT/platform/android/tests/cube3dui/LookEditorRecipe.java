package org.geminert6.cut;

import android.content.Context;
import cutnative.HighPairProject;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicBoolean;

/** Selected only for the separate 3D editor QA APK. Same private receipt API,
 * different immutable grade domain. Reuses the qualified 3D typed core. */
final class LookEditorRecipe {
    static final int BYTE_LIMIT=SoftwareCube3D.BYTE_LIMIT,ENCODED_LIMIT=4*((BYTE_LIMIT+2)/3),JSON_LIMIT=ENCODED_LIMIT+4096;
    final String kind="3D",curveSha;
    private final byte[] raw;
    private LookEditorRecipe(byte[] bytes,String digest){raw=bytes;curveSha=digest;}
    static LookEditorRecipe parse(byte[] content)throws Exception{
        if(!HighProfileQaBuild.PAIRED_CUBE3D_EDITOR_QA||content==null||content.length<1||content.length>BYTE_LIMIT)
            throw new IOException("Dedicated 3D look editing fixture required");
        byte[] sealed=content.clone();Cube3DRender valid=Cube3DRender.parse(sealed,100);
        return new LookEditorRecipe(sealed,valid.cubeSha);
    }
    String editableRevision(String base,int percent,String nonce)throws Exception{
        if(nonce==null||!nonce.matches("[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"))
            throw new IOException("Invalid 3D recipe nonce");
        Cube3DRender r=Cube3DRender.parse(raw,percent);
        return Cube3DRender.sha(("CUT/paired-rgb3d-rec709/trilinear-editable/v1\n"+r.recipe(base)+"\n"+nonce+"\n").getBytes(StandardCharsets.US_ASCII));
    }
    static final class Result{
        final HighPairNative.Output media;final String recipeRevision,curveSha;
        Result(HighPairNative.Output o,String token,String sha){media=o;recipeRevision=token;curveSha=sha;}
    }
    Result renderEditable(Context c,HighPairProject p,String base,int percent,String nonce,AtomicBoolean stop)throws Exception{
        if(!HighProfileQaBuild.PAIRED_CUBE3D_EDITOR_QA)throw new IOException("Dedicated 3D editor QA build required");
        Cube3DRender impl=Cube3DRender.parse(raw,percent);
        String nativeToken=impl.recipe(base),edit=editableRevision(base,percent,nonce);
        Cube3DRender.Result result=impl.render(c,p,base,stop);
        if(!nativeToken.equals(result.recipe)||!curveSha.equals(result.cubeSha)||percent!=result.strength){
            // Only the private uncommitted output we just obtained can be removed here.
            PairEditorFiles.removeGenerated(c.getNoBackupFilesDir().getCanonicalFile(),result.media.file);
            throw new IOException("3D output recipe mismatch");
        }
        return new Result(result.media,edit,result.cubeSha);
    }
}
