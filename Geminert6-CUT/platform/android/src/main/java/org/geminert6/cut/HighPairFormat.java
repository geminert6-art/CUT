package org.geminert6.cut;
import android.media.MediaFormat;
import android.media.MediaCodecInfo;
import java.io.IOException;
import java.nio.ByteBuffer;

/** AAC-LC stereo 48 kHz admission for the *paired* experimental lane only.
 * Exact known AudioSpecificConfig forms: LC, GA flags off, with optionally
 * an explicit "SBR absent" sync extension. Reject other profiles rather
 * than relying solely on a track label or silently throwing away audio. */
final class HighPairFormat {
    static IOException bad(){return new IOException("Paired input requires proven AAC-LC stereo 48 kHz and exact presentation.");}
    static boolean acceptsAsc(byte[] b){
        if(b==null||(b.length!=2&&b.length!=5)||(b[0]&255)!=0x11||(b[1]&255)!=0x90)return false;
        return b.length==2||((b[2]&255)==0x56&&(b[3]&255)==0xe5&&b[4]==0);
    }
    static void requireStereoLc(MediaFormat f)throws IOException {
        if(f==null||!"audio/mp4a-latm".equals(f.getString(MediaFormat.KEY_MIME))||!f.containsKey(MediaFormat.KEY_SAMPLE_RATE)
                ||f.getInteger(MediaFormat.KEY_SAMPLE_RATE)!=48000||!f.containsKey(MediaFormat.KEY_CHANNEL_COUNT)
                ||f.getInteger(MediaFormat.KEY_CHANNEL_COUNT)!=2||!f.containsKey("csd-0")
                ||(f.containsKey(MediaFormat.KEY_AAC_PROFILE)&&f.getInteger(MediaFormat.KEY_AAC_PROFILE)!=MediaCodecInfo.CodecProfileLevel.AACObjectLC))throw bad();
        ByteBuffer src=f.getByteBuffer("csd-0");
        if(src==null||src.remaining()>5)throw bad();
        byte[] data=new byte[src.remaining()];src.duplicate().get(data);if(!acceptsAsc(data))throw bad();
    }
    private HighPairFormat(){}
}
