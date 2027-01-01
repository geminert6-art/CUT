package org.geminert6.cut;
import android.content.*;
import android.database.Cursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import java.io.*;

/** Only the verified QA app can access these explicitly staged synthetic files. */
public final class LookEditorFixtureProvider extends ContentProvider {
    static final String AUTH="org.geminert6.cut.qa.lookedit",
        ROOT=HighProfileQaBuild.PAIRED_CUBE3D_EDITOR_QA?"CUT-cube3d-editor-fixtures":"CUT-look-editor-fixtures";
    @Override public boolean onCreate(){return HighProfileQaBuild.PAIRED_LOOK_EDITOR_QA;}
    private File file(Uri uri)throws FileNotFoundException{
        if(!HighProfileQaBuild.PAIRED_LOOK_EDITOR_QA||getContext()==null||uri==null||!"content".equals(uri.getScheme())||!AUTH.equals(uri.getAuthority())
                ||uri.getPathSegments().size()!=1||uri.getQuery()!=null||uri.getFragment()!=null)throw new FileNotFoundException();
        String n=uri.getLastPathSegment();
        boolean allowed=HighProfileQaBuild.PAIRED_CUBE3D_EDITOR_QA
            ? "cube-source.mp4".equals(n)||"crossmix.cube".equals(n)||"unsupported-1d.cube".equals(n)||"unsupported-domain.cube".equals(n)||"look-result.mp4".equals(n)||"bypass-result.mp4".equals(n)
            : "look-source.mp4".equals(n)||"amber-print.cube".equals(n)||"unsupported-3d.cube".equals(n)||"look-result.mp4".equals(n)||"bypass-result.mp4".equals(n);
        if(!allowed)throw new FileNotFoundException();
        try{File d=new File(getContext().getNoBackupFilesDir().getCanonicalFile(),ROOT),f=new File(d,n);
            if(!d.equals(d.getCanonicalFile())||!f.equals(f.getCanonicalFile())||!f.isFile())throw new FileNotFoundException();return f;}
        catch(IOException e){throw new FileNotFoundException();}
    }
    @Override public ParcelFileDescriptor openFile(Uri uri,String mode)throws FileNotFoundException{
        File f=file(uri);String n=f.getName();
        if("r".equals(mode))return ParcelFileDescriptor.open(f,ParcelFileDescriptor.MODE_READ_ONLY);
        if("rw".equals(mode)&&("look-result.mp4".equals(n)||"bypass-result.mp4".equals(n)))return ParcelFileDescriptor.open(f,ParcelFileDescriptor.MODE_READ_WRITE);
        throw new FileNotFoundException("Synthetic input is read-only");
    }
    @Override public String getType(Uri uri){return uri.getLastPathSegment()!=null&&uri.getLastPathSegment().endsWith(".cube")?"application/octet-stream":"video/mp4";}
    @Override public Cursor query(Uri u,String[] p,String s,String[] a,String o){return null;}
    @Override public Uri insert(Uri u,ContentValues v){throw new UnsupportedOperationException();}
    @Override public int delete(Uri u,String s,String[] a){throw new UnsupportedOperationException();}
    @Override public int update(Uri u,ContentValues v,String s,String[] a){throw new UnsupportedOperationException();}
}
