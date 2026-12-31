package org.geminert6.cut;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;

public final class AacEditProofTest {
 static byte[] words(int... values)throws IOException{ByteArrayOutputStream b=new ByteArrayOutputStream();DataOutputStream d=new DataOutputStream(b);for(int v:values)d.writeInt(v);return b.toByteArray();}
 static byte[] ascii(String s){return s.getBytes(StandardCharsets.US_ASCII);}
 static byte[] box(String name,byte[]... data)throws IOException{ByteArrayOutputStream b=new ByteArrayOutputStream();int n=8;for(byte[] v:data)n+=v.length;DataOutputStream d=new DataOutputStream(b);d.writeInt(n);d.write(ascii(name));for(byte[] v:data)d.write(v);return b.toByteArray();}
 static byte[] fixture(int rate,int entries,int packets,int count,boolean duplicate)throws IOException{
  byte[] video=box("trak",box("mdia",box("hdlr",words(0,0),ascii("vide"))));
  byte[] audio=box("trak",box("mdia",box("hdlr",words(0,0),ascii("soun")),box("mdhd",words(0,0,0,48000,154624)),box("minf",box("stbl",box("stts",words(0,1,packets,1024)),box("stsz",words(0,1,count))))),box("edts",box("elst",words(0,entries,3200,1024,rate))));
  byte[] mvhd=box("mvhd",words(0,0,0,1000,3200));
  return concat(box("ftyp",ascii("isom0000")),box("mdat",new byte[1]),duplicate?box("moov",mvhd,mvhd,video,audio):box("moov",mvhd,video,audio));
 }
 static byte[] concat(byte[]... b)throws IOException{ByteArrayOutputStream o=new ByteArrayOutputStream();for(byte[] a:b)o.write(a);return o.toByteArray();}
 static void need(boolean ok){if(!ok)throw new AssertionError("strict AAC edit test failed");}
 static AacEditProof read(byte[] bytes)throws IOException{File f=File.createTempFile("aac-edit-test",".mp4");try{Files.write(f.toPath(),bytes);return AacEditProof.read(f);}finally{Files.deleteIfExists(f.toPath());}}
 static void refuses(byte[] bytes)throws IOException{try{read(bytes);throw new AssertionError("invalid edit accepted");}catch(IOException expected){}}
 public static void main(String[] args)throws Exception {
  AacEditProof p=read(fixture(0x10000,1,151,151,false));
  need(p.coded==154624&&p.present==153600&&p.start==1024&&p.padding==0);
  need(p.admits(3221333,153600,0,true,1024,true,0));
  need(p.admits(3200000,153600,1024,true,1024,true,0));
  need(!p.admits(3200000,154624,0,true,1024,true,0));
  need(!p.admits(3200000,153600,1,true,1024,true,0));
  need(!p.admits(3200000,153600,0,false,1024,true,0));
  need(!p.admits(3200000,153600,0,true,1023,true,0));
  need(!p.admits(3200000,153600,0,true,1024,false,0));
  need(!p.admits(3200000,153600,0,true,1024,true,1));
  need(!p.admits(3199990,153600,0,true,1024,true,0));
  refuses(fixture(0x20000,1,151,151,false));
  refuses(fixture(0x10000,2,151,151,false));
  refuses(fixture(0x10000,1,150,151,false));
  refuses(fixture(0x10000,1,151,150,false));
  refuses(fixture(0x10000,1,151,151,true));
  if(args.length==1){AacEditProof real=AacEditProof.read(new File(args[0]));need(real.present==153600&&real.start==1024&&real.coded==154624);}
  System.out.println("Strict AAC edit table and clock proof passed.");
 }
}
