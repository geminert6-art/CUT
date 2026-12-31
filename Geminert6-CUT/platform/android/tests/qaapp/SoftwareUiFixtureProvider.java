package org.geminert6.cut;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.IOException;

/** App-private synthetic fixture provider, compiled and registered only in the
 * explicit disposable software-only UI QA app. Never serves user documents. */
public final class SoftwareUiFixtureProvider extends ContentProvider {
    static final String AUTHORITY="org.geminert6.cut.qa.fixture";
    static final String ROOT="CUT-software-ui-qa-fixtures";
    @Override public boolean onCreate(){return HighProfileQaBuild.SOFTWARE_EDITOR_QA;}
    private String name(Uri uri)throws FileNotFoundException {
        if(uri==null||!"content".equals(uri.getScheme())||!AUTHORITY.equals(uri.getAuthority())
                ||uri.getPathSegments().size()!=1||uri.getQuery()!=null||uri.getFragment()!=null)throw new FileNotFoundException("Unknown QA fixture");
        String n=uri.getPathSegments().get(0);
        if(!"silent.mp4".equals(n)&&!"tone.mp4".equals(n)&&!"output.mp4".equals(n)&&!"bad-output.mp4".equals(n))
            throw new FileNotFoundException("Unknown QA fixture");
        return n;
    }
    private File file(String name)throws FileNotFoundException {
        try{
            if(!HighProfileQaBuild.SOFTWARE_EDITOR_QA||getContext()==null)throw new IOException();
            File root=new File(getContext().getNoBackupFilesDir(),ROOT).getCanonicalFile(),f=new File(root,name);
            if(!root.equals(new File(getContext().getNoBackupFilesDir().getCanonicalFile(),ROOT))||!root.isDirectory()
                    ||!f.equals(f.getCanonicalFile())||!f.isFile())throw new IOException();
            return f;
        }catch(IOException e){throw new FileNotFoundException("No admitted synthetic fixture");}
    }
    @Override public ParcelFileDescriptor openFile(Uri uri,String mode)throws FileNotFoundException {
        String n=name(uri);
        if("r".equals(mode))return ParcelFileDescriptor.open(file(n.equals("bad-output.mp4")?"tone.mp4":n),ParcelFileDescriptor.MODE_READ_ONLY);
        if("w".equals(mode)&&(n.equals("output.mp4")||n.equals("bad-output.mp4")))
            return ParcelFileDescriptor.open(file(n),ParcelFileDescriptor.MODE_WRITE_ONLY|ParcelFileDescriptor.MODE_TRUNCATE);
        throw new FileNotFoundException("QA fixture is read-only or mode unsupported");
    }
    @Override public Cursor query(Uri uri,String[] projection,String selection,String[] selectionArgs,String sortOrder){
        try{
            String n=name(uri);String[] columns=projection==null?new String[]{OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE}:projection;
            Object[] row=new Object[columns.length];
            for(int i=0;i<columns.length;i++)row[i]=OpenableColumns.DISPLAY_NAME.equals(columns[i])?n:OpenableColumns.SIZE.equals(columns[i])?file(n).length():null;
            MatrixCursor c=new MatrixCursor(columns);c.addRow(row);return c;
        }catch(FileNotFoundException e){return null;}
    }
    @Override public String getType(Uri uri){try{name(uri);return "video/mp4";}catch(FileNotFoundException e){return null;}}
    @Override public Uri insert(Uri u,ContentValues v){throw new UnsupportedOperationException();}
    @Override public int update(Uri u,ContentValues v,String s,String[] a){throw new UnsupportedOperationException();}
    @Override public int delete(Uri u,String s,String[] a){throw new UnsupportedOperationException();}
}
