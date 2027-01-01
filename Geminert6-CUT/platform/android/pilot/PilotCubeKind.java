package org.geminert6.cut;

import java.io.IOException;
import java.nio.charset.StandardCharsets;

/** Pure bounded classifier; exact typed parser follows, never fallback. */
final class PilotCubeKind {
    private static final int BYTE_LIMIT=SoftwareCube3D.BYTE_LIMIT;
    static String documentKind(byte[] content)throws IOException{
        if(content==null||content.length<1||content.length>BYTE_LIMIT)throw new IOException("Choose one bounded 1D or 3D .cube.");
        for(byte b:content)if((b<32&&b!='\n'&&b!='\r'&&b!='\t')||b>126)throw new IOException("Choose an ASCII .cube.");
        int declarations=0;String selected=null;
        for(String line:new String(content,StandardCharsets.US_ASCII).replace("\r\n","\n").split("\n",-1)){
            if(line.length()>256||line.indexOf('\r')>=0)throw new IOException("Invalid .cube lines.");
            int comment=line.indexOf('#');String t=(comment<0?line:line.substring(0,comment)).trim();
            if(t.isEmpty())continue;
            String key=t.split("[ \\t]+",2)[0];
            if("LUT_1D_SIZE".equals(key)||"LUT_3D_SIZE".equals(key)){
                declarations++;selected="LUT_1D_SIZE".equals(key)?"1D":"3D";
            }
        }
        if(declarations!=1)throw new IOException("A single unmixed 1D or 3D LUT declaration is required.");
        return selected;
    }
}
