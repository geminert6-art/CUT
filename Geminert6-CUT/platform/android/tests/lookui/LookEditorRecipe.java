package org.geminert6.cut;

import android.content.Context;
import cutnative.HighPairProject;
import java.util.concurrent.atomic.AtomicBoolean;

/** Exactly the existing 1D editable recipe contract, compiled only in its UI APK. */
final class LookEditorRecipe {
    static final int BYTE_LIMIT=SoftwareCurve1D.LENGTH_LIMIT,ENCODED_LIMIT=44000,JSON_LIMIT=48*1024;
    final String kind="1D",curveSha;private final PairedCurveRender impl;
    private LookEditorRecipe(PairedCurveRender r){impl=r;curveSha=r.curveSha;}
    static LookEditorRecipe parse(byte[] content)throws Exception{return new LookEditorRecipe(PairedCurveRender.parse(content));}
    String editableRevision(String base,int percent,String nonce)throws Exception{return impl.editableRevision(base,percent,nonce);}
    static final class Result{
        final HighPairNative.Output media;final String recipeRevision,curveSha;
        Result(PairedCurveRender.Result r){media=r.media;recipeRevision=r.recipeRevision;curveSha=r.curveSha;}
    }
    Result renderEditable(Context c,HighPairProject p,String base,int percent,String nonce,AtomicBoolean stop)throws Exception{
        return new Result(impl.renderEditable(c,p,base,percent,nonce,stop));
    }
}
