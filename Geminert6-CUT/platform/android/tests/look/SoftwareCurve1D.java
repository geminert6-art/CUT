package org.geminert6.cut;

import java.io.IOException;
import java.math.BigDecimal;
import java.nio.charset.StandardCharsets;
import java.util.regex.Pattern;

/** Immutable experimental 1D .cube transform on gamma-encoded BT.709 RGB values.
 * Accept only explicitly understood colour data. Never infer log/HDR or modify files.
 * This class is compiled in the isolated look app APK only, never the regular app or ordinary editor. */
final class SoftwareCurve1D {
    static final int LENGTH_LIMIT = 32768;
    private static final Pattern NUMBER = Pattern.compile("[+-]?(?:[0-9]+(?:\\.[0-9]*)?|\\.[0-9]+)(?:[eE][+-]?[0-9]+)?");
    // User-selected documents use a bounded decimal exponent and exact
    // mathematical bounds before conversion to the old qualified kernel.
    private static final Pattern PILOT_NUMBER = Pattern.compile("[+-]?(?:[0-9]+(?:\\.[0-9]*)?|\\.[0-9]+)(?:[eE][+-]?[0-9]{1,2})?");
    private final int[][] table = new int[3][256];
    private final boolean identity;

    private SoftwareCurve1D(double[][] rows) {
        boolean same = true;
        for (int c=0;c<3;c++) for (int x=0;x<256;x++) {
            int n=x*(rows.length-1), lower=n/255, part=n%255;
            double mapped=(255-part)*rows[lower][c]+part*rows[Math.min(lower+1,rows.length-1)][c];
            table[c][x]=(int)Math.floor(mapped+0.5);
            same &= table[c][x]==x;
        }
        identity=same;
    }

    private static IOException bad(){return new IOException("Unsupported bounded unit-domain RGB 1D .cube curve.");}
    private static double decimal(String s)throws IOException {
        if(s.length()>24||!NUMBER.matcher(s).matches())throw bad();
        double v;
        try{v=Double.parseDouble(s);}catch(NumberFormatException e){throw bad();}
        if(!Double.isFinite(v)||v<0||v>1)throw bad();
        return v;
    }
    private static BigDecimal exactDecimal(String s)throws IOException {
        if(s.length()>24||!PILOT_NUMBER.matcher(s).matches())throw bad();
        BigDecimal d;
        try{d=new BigDecimal(s);}catch(NumberFormatException e){throw bad();}
        if(d.compareTo(BigDecimal.ZERO)<0||d.compareTo(BigDecimal.ONE)>0)throw bad();
        return d;
    }
    static SoftwareCurve1D parse(byte[] content)throws IOException {return parse(content,false);}
    static SoftwareCurve1D parsePilot(byte[] content)throws IOException {return parse(content,true);}
    private static SoftwareCurve1D parse(byte[] content,boolean exact)throws IOException {
        if(content==null||content.length<1||content.length>LENGTH_LIMIT)throw bad();
        for(byte b:content)if((b<32&&b!='\n'&&b!='\r'&&b!='\t')||b>126)throw bad();
        double[][] rows=null;
        boolean title=false,min=false,max=false;
        int count=0;
        for(String raw:new String(content,StandardCharsets.US_ASCII).replace("\r\n","\n").split("\n",-1)) {
            if(raw.length()>256||raw.indexOf('\r')>=0)throw bad();
            int comment=raw.indexOf('#');String line=(comment<0?raw:raw.substring(0,comment)).trim();
            if(line.isEmpty())continue;
            String[] fields=line.split("[ \\t]+");
            if(fields[0].equals("TITLE")) {
                if(title||count!=0||!line.matches("TITLE[ \\t]+\"[A-Za-z0-9 ._/-]{1,72}\""))throw bad();
                title=true;
            } else if(fields[0].equals("LUT_1D_SIZE")) {
                if(rows!=null||fields.length!=2||!fields[1].matches("[1-9][0-9]{0,2}"))throw bad();
                int size=Integer.parseInt(fields[1]);if(size<2||size>256)throw bad(); rows=new double[size][3];
            } else if(fields[0].equals("DOMAIN_MIN")||fields[0].equals("DOMAIN_MAX")) {
                boolean lo=fields[0].equals("DOMAIN_MIN");if(count!=0||fields.length!=4||(lo?min:max))throw bad();
                for(int i=1;i<4;i++){
                    if(exact){
                        if(exactDecimal(fields[i]).compareTo(lo?BigDecimal.ZERO:BigDecimal.ONE)!=0)throw bad();
                    }else if(decimal(fields[i])!=(lo?0.0:1.0))throw bad();
                }
                if(lo)min=true;else max=true;
            } else {
                if(rows==null||count>=rows.length||fields.length!=3)throw bad();
                for(int i=0;i<3;i++){
                    if(exact)exactDecimal(fields[i]);
                    // Preserve qualified interpolation and rounding for
                    // admitted values; exact comparison is admission only.
                    rows[count][i]=decimal(fields[i]);
                }count++;
            }
        }
        if(rows==null||count!=rows.length)throw bad();
        return new SoftwareCurve1D(rows);
    }
    private SoftwareCurve1D(SoftwareCurve1D original,int percent)throws IOException{
        if(percent<0||percent>100)throw bad();
        boolean same=true;
        for(int c=0;c<3;c++)for(int x=0;x<=255;x++){
            table[c][x]=((100-percent)*x+percent*original.table[c][x]+50)/100;
            same&=table[c][x]==x;
        }
        identity=same;
    }
    SoftwareCurve1D atStrength(int percent)throws IOException{
        if(percent==100)return this;
        return new SoftwareCurve1D(this,percent);
    }
    boolean isIdentity(){return identity;}
    private static int clamp(int value,int lo,int hi){return value<lo?lo:Math.min(value,hi);}
    /** Studio-range 8-bit planar Y,U,V; chroma represents each 2x2 block.
     * Sum the four mapped chroma values before the single final rounding.
     * No frame-sized scratch or per-pixel allocations; no source I/O. */
    void grade(byte[] p,int width,int height)throws IOException {
        if(width!=1280||height!=720||p==null||p.length!=width*height*3/2)throw bad();
        if(identity)return; // preserve code values, including legal head/footroom, exactly.
        int area=width*height;
        for(int row=0;row<height;row+=2)for(int col=0;col<width;col+=2){
            int ci=(row/2)*(width/2)+col/2;
            int u=(p[area+ci]&255)-128,v=(p[area+area/4+ci]&255)-128;
            int dr=29372*v,dg=-3494*u-8731*v,db=34610*u,ru=0,rv=0;
            for(int rowOffset=0;rowOffset<2;rowOffset++){
                int start=(row+rowOffset)*width+col;
                for(int i=start;i<=start+1;i++){
                    int y=19077*((p[i]&255)-16);
                    int r=table[0][clamp((y+dr+8192)>>14,0,255)];
                    int g=table[1][clamp((y+dg+8192)>>14,0,255)];
                    int b=table[2][clamp((y+db+8192)>>14,0,255)];
                    p[i]=(byte)clamp(16+((2991*r+10064*g+1016*b+8192)>>14),16,235);
                    ru+=-1649*r-5547*g+7196*b;
                    rv+=7196*r-6536*g-660*b;
                }
            }
            p[area+ci]=(byte)clamp(128+((ru+32768)>>16),16,240);
            p[area+area/4+ci]=(byte)clamp(128+((rv+32768)>>16),16,240);
        }
    }
}
