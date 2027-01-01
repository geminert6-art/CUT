package org.geminert6.cut;

/** Deterministic ownership handoff checks; no player, device or fixture. */
public final class ReviewLeaseTicketHostTest {
    private static final class Lease implements AutoCloseable{
        int closes;public void close(){if(++closes!=1)throw new AssertionError("double close");}
    }
    private static void need(boolean ok){if(!ok)throw new AssertionError("review ticket contract");}
    public static void main(String[] args)throws Exception{
        ReviewLeaseTicket<Lease> t=new ReviewLeaseTicket<>();Lease a=new Lease();
        need(t.offer(a)&&t.take()==a&&t.take()==null);t.revoke();need(a.closes==0);a.close();
        t=new ReviewLeaseTicket<>();a=new Lease();t.revoke();need(!t.offer(a)&&a.closes==1&&t.take()==null);t.revoke();
        t=new ReviewLeaseTicket<>();a=new Lease();need(t.offer(a));t.revoke();t.revoke();need(a.closes==1&&t.take()==null);
        t=new ReviewLeaseTicket<>();a=new Lease();Lease b=new Lease();need(t.offer(a)&&!t.offer(b)&&b.closes==1&&t.take()==a);a.close();t.revoke();
        t=new ReviewLeaseTicket<>();a=new Lease();need(t.offer(a)&&t.take()==a);b=new Lease();need(!t.offer(b)&&b.closes==1);a.close();t.revoke();
        t=new ReviewLeaseTicket<>();a=new Lease();need(t.take()==null&&t.offer(a)&&t.take()==a);a.close();
        t=new ReviewLeaseTicket<>();boolean refused=false;try{t.offer(null);}catch(IllegalArgumentException expected){refused=true;}need(refused&&t.take()==null);
        t=new ReviewLeaseTicket<>();a=new Lease();need(t.offer(a));t.revoke();b=new Lease();need(!t.offer(b)&&a.closes==1&&b.closes==1);
        System.out.println("8 private review lease ownership, cancellation, late result and exactly-once release contracts passed.");
    }
}
