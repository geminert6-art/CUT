package org.geminert6.cut;

import java.io.IOException;
import java.math.BigDecimal;
import java.math.RoundingMode;
import java.nio.charset.StandardCharsets;
import java.util.regex.Pattern;

/**
 * Experimental SDR gamma-encoded RGB 3D .cube, explicit red-fastest storage.
 * The only supported display domain is [0,1]^3. Interpolate each of the three
 * independent OUTPUT components over the full input lattice; no separable
 * approximation, implicit log transform, adaptive color space or fallback.
 */
final class SoftwareCube3D {
    static final int BYTE_LIMIT=512*1024,MAX_EDGE=17;
    private static final Pattern NUM=Pattern.compile("[+-]?(?:[0-9]+(?:\\.[0-9]*)?|\\.[0-9]+)(?:[eE][+-]?[0-9]{1,2})?");
    private final int edge;
    private final int[] lattice;
    private final int[] lo=new int[256],hi=new int[256],fraction=new int[256];
    private SoftwareCube3D(int edge,int[] values){
        this.edge=edge;lattice=values;
        for(int c=0;c<256;c++){
            int x=c*(edge-1);lo[c]=x/255;hi[c]=Math.min(lo[c]+1,edge-1);fraction[c]=x%255;
        }
    }
    private static IOException bad(){return new IOException("Unsupported unit-domain bounded RGB 3D .cube.");}
    private static BigDecimal decimal(String v)throws IOException{
        if(v.length()>24||!NUM.matcher(v).matches())throw bad();
        // Exponent syntax is bounded to two digits above. Exact decimal
        // comparisons refuse values a binary double might round into [0,1].
        BigDecimal d;
        try{d=new BigDecimal(v);}catch(NumberFormatException e){throw bad();}
        if(d.compareTo(BigDecimal.ZERO)<0||d.compareTo(BigDecimal.ONE)>0)throw bad();return d;
    }
    static SoftwareCube3D parse(byte[] content)throws IOException{
        if(content==null||content.length==0||content.length>BYTE_LIMIT)throw bad();
        for(byte b:content)if((b<32&&b!='\n'&&b!='\r'&&b!='\t')||b>126)throw bad();
        int size=0,count=0;int[] lattice=null;boolean title=false,min=false,max=false;
        String text=new String(content,StandardCharsets.US_ASCII).replace("\r\n","\n");
        for(String raw:text.split("\n",-1)){
            if(raw.length()>256||raw.indexOf('\r')>=0)throw bad();
            int comment=raw.indexOf('#');String line=(comment<0?raw:raw.substring(0,comment)).trim();
            if(line.isEmpty())continue;
            String[] parts=line.split("[ \\t]+");
            if("TITLE".equals(parts[0])){
                if(title||count!=0||!line.matches("TITLE[ \\t]+\"[A-Za-z0-9 ._/-]{1,72}\""))throw bad();title=true;
            }else if("LUT_3D_SIZE".equals(parts[0])){
                if(lattice!=null||parts.length!=2||!parts[1].matches("[1-9][0-9]?"))throw bad();
                size=Integer.parseInt(parts[1]);if(size<2||size>MAX_EDGE)throw bad();
                lattice=new int[size*size*size*3];
            }else if("DOMAIN_MIN".equals(parts[0])||"DOMAIN_MAX".equals(parts[0])){
                boolean lower="DOMAIN_MIN".equals(parts[0]);
                if(count!=0||parts.length!=4||(lower?min:max))throw bad();
                for(int k=1;k<=3;k++)if(decimal(parts[k]).compareTo(lower?BigDecimal.ZERO:BigDecimal.ONE)!=0)throw bad();
                if(lower)min=true;else max=true;
            }else{
                if(lattice==null||parts.length!=3||count>=lattice.length)throw bad();
                for(String p:parts)lattice[count++]=decimal(p).multiply(BigDecimal.valueOf(65535)).setScale(0,RoundingMode.HALF_UP).intValueExact();
            }
        }
        if(lattice==null||count!=lattice.length)throw bad();
        return new SoftwareCube3D(size,lattice);
    }
    private static int clamp(int x,int min,int max){return x<min?min:Math.min(x,max);}
    private static boolean admitted(int strength){return strength==0||strength==50||strength==100;}
    // All interpolation is in bounded Q16 code values. Each intermediate
    // is rounded once, with 32-bit products safely below 16,711,553.
    private static int lerp(int a,int b,int t){return ((255-t)*a+t*b+127)/255;}
    private int component(int a,int b,int c,int d,int e,int f,int g,int h,int comp,int x,int y,int z){
        int p=lerp(lattice[a+comp],lattice[b+comp],x),q=lerp(lattice[c+comp],lattice[d+comp],x);
        int r=lerp(lattice[e+comp],lattice[f+comp],x),s=lerp(lattice[g+comp],lattice[h+comp],x);
        return lerp(lerp(p,q,y),lerp(r,s,y),z);
    }
    private static int blend(int source,int corrected,int strength){
        int mixed=((100-strength)*source*257+strength*corrected+50)/100;
        return (mixed+128)/257;
    }
    private int map(int r,int g,int b,int strength){
        if(strength==0)return (r<<16)|(g<<8)|b;
        int r0=lo[r]*3,r1=hi[r]*3,g0=lo[g]*edge*3,g1=hi[g]*edge*3;
        int b0=lo[b]*edge*edge*3,b1=hi[b]*edge*edge*3;
        int a=b0+g0+r0,u=b0+g0+r1,c=b0+g1+r0,d=b0+g1+r1;
        int e=b1+g0+r0,f=b1+g0+r1,v=b1+g1+r0,h=b1+g1+r1;
        int x=fraction[r],y=fraction[g],z=fraction[b];
        return (blend(r,component(a,u,c,d,e,f,v,h,0,x,y,z),strength)<<16)|
            (blend(g,component(a,u,c,d,e,f,v,h,1,x,y,z),strength)<<8)|
             blend(b,component(a,u,c,d,e,f,v,h,2,x,y,z),strength);
    }
    int rgb(int r,int g,int b,int strength)throws IOException{
        if(r<0||r>255||g<0||g>255||b<0||b>255||!admitted(strength))throw bad();
        return map(r,g,b,strength);
    }
    // Same qualified studio-range 8-bit BT.709 packing as the 1D kernel,
    // but map the complete RGB triplet jointly in each pixel. Preserve
    // zero-strength EXACTLY; no encode/decode or rounding here on bypass.
    // Chroma is averaged only after applying the actual four RGB transforms.
    void grade(byte[] packed,int width,int height,int strength)throws IOException{
        if(width!=1280||height!=720||packed==null||packed.length!=width*height*3/2||!admitted(strength))throw bad();
        if(strength==0)return;
        int area=width*height;
        for(int y=0;y<height;y+=2)for(int x=0;x<width;x+=2){
            int ci=(y/2)*(width/2)+x/2;
            int u=(packed[area+ci]&255)-128,v=(packed[area+area/4+ci]&255)-128;
            int dr=29372*v,dg=-3494*u-8731*v,db=34610*u,ru=0,rv=0;
            for(int row=0;row<2;row++){
                int start=(y+row)*width+x;
                for(int i=start;i<=start+1;i++){
                    int ly=19077*((packed[i]&255)-16);
                    int rgb=map(clamp((ly+dr+8192)>>14,0,255),clamp((ly+dg+8192)>>14,0,255),clamp((ly+db+8192)>>14,0,255),strength);
                    int r=(rgb>>>16)&255,g=(rgb>>>8)&255,b=rgb&255;
                    packed[i]=(byte)clamp(16+((2991*r+10064*g+1016*b+8192)>>14),16,235);
                    ru+=-1649*r-5547*g+7196*b;rv+=7196*r-6536*g-660*b;
                }
            }
            packed[area+ci]=(byte)clamp(128+((ru+32768)>>16),16,240);
            packed[area+area/4+ci]=(byte)clamp(128+((rv+32768)>>16),16,240);
        }
    }
}
