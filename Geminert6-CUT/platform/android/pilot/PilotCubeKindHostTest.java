package org.geminert6.cut;

import java.io.IOException;
import java.nio.charset.StandardCharsets;

public final class PilotCubeKindHostTest {
    private static byte[] text(String s){return s.getBytes(StandardCharsets.US_ASCII);}
    private static void need(boolean b)throws IOException{if(!b)throw new IOException("Pilot cube-kind admission");}
    private static String select(String s,String requested)throws Exception{
        byte[] raw=text(s);String actual=PilotCubeKind.documentKind(raw);
        if(!actual.equals(requested))throw new IOException("Chosen document kind does not match control");
        if(actual.equals("1D"))SoftwareCurve1D.parsePilot(raw);else SoftwareCube3D.parse(raw);
        return actual;
    }
    private static void denied(String s,String requested)throws Exception{
        try{select(s,requested);throw new AssertionError("unexpected cube acceptance");}catch(IOException expected){}
    }
    public static void main(String[] args)throws Exception{
        String one="TITLE \"RGB curve\"\r\n# comment mentioning LUT_3D_SIZE\nLUT_1D_SIZE 2\n0 0 0\n1 1 1\n";
        String three="LUT_3D_SIZE 2\n0 0 0\n1 0 0\n0 1 0\n1 1 0\n0 0 1\n1 0 1\n0 1 1\n1 1 1\n";
        need(select(one,"1D").equals("1D")&&select(three,"3D").equals("3D"));
        denied(one,"3D");denied(three,"1D");denied(one+three,"1D");denied(three+one,"3D");denied(one+one,"1D");denied(three+three,"3D");
        denied("# LUT_1D_SIZE 2\n0 0 0\n1 1 1\n","1D");denied("LUT_3D_SIZE 33\n","3D");denied("LUT_1D_SIZE 2\n0 0 0\n","1D");
        denied("DOMAIN_MIN 0 1e-99 0\n"+three,"3D");denied("DOMAIN_MAX 1 .9 1\n"+one,"1D");
        // These malformed mathematical values can round to 0 or 1 under
        // binary double, but the user-facing pilot must refuse them.
        String data="LUT_1D_SIZE 2\n0 0 0\n1 1 1\n";
        String[] roundedIntoBounds={
            "DOMAIN_MIN 0 1e-324 0\n"+data,
            "DOMAIN_MIN -1e-999 0 0\n"+data,
            "DOMAIN_MAX 1 .99999999999999999999999 1\n"+data,
            "DOMAIN_MAX 1 1.0000000000000000000001 1\n"+data,
            data.replace("0 0 0","0 -1e-324 0"),
            data.replace("1 1 1","1 1.0000000000000000000001 1"),
            data.replace("0 0 0","0 0e999999999 0")
        };
        for(String invalid:roundedIntoBounds){
            // Demonstrate the old fixture-only route stays distinct.
            SoftwareCurve1D.parse(text(invalid));
            denied(invalid,"1D");
        }
        for(String invalid:new String[]{
            "DOMAIN_MIN 0 1e-99 0\n"+data,
            "DOMAIN_MAX 1 1.00001 1\n"+data,
            data.replace("0 0 0","0 -1e-99 0"),
            data.replace("1 1 1","1 1.00001 1"),
            data.replace("0 0 0","0 NaN 0")})denied(invalid,"1D");
        String exact="DOMAIN_MIN -0.00 0e-99 +0\nDOMAIN_MAX 1.000 +1e0 100e-2\nLUT_1D_SIZE 3\n0 1e-99 .25\n.5 .65 .75\n1 .99 1.000\n";
        need(select(exact,"1D").equals("1D"));
        SoftwareCurve1D legacy=SoftwareCurve1D.parse(text(exact)),strict=SoftwareCurve1D.parsePilot(text(exact));
        byte[] frame=new byte[1280*720*3/2];new java.util.Random(325).nextBytes(frame);
        for(int strength:new int[]{0,50,100}){
            byte[] a=frame.clone(),b=frame.clone();
            legacy.atStrength(strength).grade(a,1280,720);strict.atStrength(strength).grade(b,1280,720);
            need(java.util.Arrays.equals(a,b));
        }
        System.out.println("Pilot exact decimal: 7 rounded/bounded exponent negatives, 5 mathematical negatives and strict/legacy 0/50/100 kernel byte equality.");
        for(byte[] bad:new byte[][]{null,new byte[0],new byte[]{(byte)128},new byte[SoftwareCube3D.BYTE_LIMIT+1]}){
            try{PilotCubeKind.documentKind(bad);throw new AssertionError("invalid classifier bytes accepted");}catch(IOException expected){}
        }
        System.out.println("Pilot typed-kind selection: explicit valid 1D/3D, mismatched, mixed, duplicate, malformed, invalid domain and byte-limit refusals passed without fallback.");
    }
}
