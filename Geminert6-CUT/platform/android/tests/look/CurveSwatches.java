package org.geminert6.cut;

import java.io.IOException;

/** Compare 1,280 full-color patch centers, exactly aligned by frame and channel.
 * At most 6 code values at any point and mean <=2.5 per plane on every frame.
 * These tolerances allow AVC and RGB conversion rounding, not a frame search. */
final class CurveSwatches {
    static final int BYTES=40*32*3;
    private CurveSwatches(){}
    static void verify(byte[] ref,byte[] got)throws IOException{
        if(ref==null||got==null||ref.length!=BYTES||got.length!=BYTES)throw new IOException("curve oracle length");
        for(int f=0;f<40;f++)for(int plane=0;plane<3;plane++){
            int sum=0;
            for(int cell=0;cell<32;cell++){
                int i=(f*32+cell)*3+plane, d=Math.abs((ref[i]&255)-(got[i]&255));
                if(d>6)throw new IOException("curve color differs at a checked patch");sum+=d;
            }
            if(sum>80)throw new IOException("curve grade drifts on a color plane");
        }
    }
    static boolean rejects(byte[] ref,byte[] got){
        try{verify(ref,got);return false;}catch(IOException expected){return true;}
    }
}
