package org.geminert6.cut;
import android.content.*;
import android.database.Cursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import java.io.*;

/** Private canned documents only; reachable exclusively by the explicit QA app sandbox. */
public final class PairEditorFixtureProvider extends ContentProvider{
    static final String AUTH="org.geminert6.cut.qa.paired",ROOT="CUT-paired-editor-fixtures";
    @Override public boolean onCreate(){return HighProfileQaBuild.PAIRED_EDITOR_QA;}
    private File file(Uri uri)throws FileNotFoundException{
        if(!HighProfileQaBuild.PAIRED_EDITOR_QA||getContext()==null||uri==null||!"content".equals(uri.getScheme())||!AUTH.equals(uri.getAuthority())
                ||uri.getPathSegments().size()!=1||uri.getFragment()!=null||uri.getQuery()!=null)throw new FileNotFoundException();
        String n=uri.getLastPathSegment();if(!"paired-av.mp4".equals(n)&&!"silent.mp4".equals(n)&&!"bad.mp4".equals(n)&&!"result.mp4".equals(n))throw new FileNotFoundException();
        try{File d=new File(getContext().getNoBackupFilesDir().getCanonicalFile(),ROOT),f=new File(d,n);if(!d.equals(d.getCanonicalFile())||!f.equals(f.getCanonicalFile())||!f.isFile())throw new FileNotFoundException();return f;}
        catch(IOException e){throw new FileNotFoundException();}
    }
    @Override public ParcelFileDescriptor openFile(Uri uri,String mode)throws FileNotFoundException{
        File f=file(uri);String n=f.getName();
        if("r".equals(mode)){
            // Distinguish failed *post-write* read-back from a refusal to clobber a nonempty file.
            if("bad.mp4".equals(n)&&f.length()>0)f=file(Uri.parse("content://"+AUTH+"/silent.mp4"));
            return ParcelFileDescriptor.open(f,ParcelFileDescriptor.MODE_READ_ONLY);
        }
        if("rw".equals(mode)&&("result.mp4".equals(n)||"bad.mp4".equals(n)))return ParcelFileDescriptor.open(f,ParcelFileDescriptor.MODE_READ_WRITE);
        throw new FileNotFoundException("Synthetic fixture is read-only");
    }
    @Override public String getType(Uri u){return "video/mp4";}
    @Override public Cursor query(Uri u,String[] p,String s,String[] a,String o){return null;}
    @Override public Uri insert(Uri u,ContentValues v){throw new UnsupportedOperationException();}
    @Override public int delete(Uri u,String s,String[] a){throw new UnsupportedOperationException();}
    @Override public int update(Uri u,ContentValues v,String s,String[] a){throw new UnsupportedOperationException();}
}
