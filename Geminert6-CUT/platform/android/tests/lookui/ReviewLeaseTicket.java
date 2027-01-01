package org.geminert6.cut;

/** Single-use handoff of an opened owned-private review lease from IO to UI.
 * Revocation closes a pending lease; a late worker can never deliver after
 * cancellation. A taken lease belongs solely to the UI controller. */
final class ReviewLeaseTicket<T extends AutoCloseable> {
    private T pending;
    private boolean revoked,offered;
    synchronized boolean offer(T v)throws Exception{
        if(v==null)throw new IllegalArgumentException("Missing review lease");
        if(revoked||offered){v.close();return false;}
        offered=true;pending=v;return true;
    }
    synchronized T take(){
        if(revoked)return null;
        T v=pending;pending=null;return v;
    }
    synchronized void revoke()throws Exception{
        revoked=true;T v=pending;pending=null;if(v!=null)v.close();
    }
}
