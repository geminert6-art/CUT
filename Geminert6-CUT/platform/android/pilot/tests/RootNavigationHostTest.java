package org.geminert6.cut.colorpilot.qualification;

import static org.geminert6.cut.colorpilot.qualification.RootNavigation.Observation.*;

/** Deterministic finite reacquisition contracts, not a simulated picker pass. */
public final class RootNavigationHostTest {
    private static final class Driver implements RootNavigation.Driver {
        final RootNavigation.Observation[] events;final int waitLimit;
        int observed,waits,clicks;
        Driver(int w,RootNavigation.Observation... e){waitLimit=w;events=e;}
        public RootNavigation.Observation observeAndClick(){
            RootNavigation.Observation r=events[Math.min(observed++,events.length-1)];
            if(r==CLICKED||r==CLICK_REFUSED)clicks++;
            return r;
        }
        public boolean waitForReobserve(){return ++waits<=waitLimit;}
    }
    private static void need(boolean b){if(!b)throw new AssertionError("root navigation policy");}
    private static void check(RootNavigation.Observation expected,int observed,int clicks,int wait,RootNavigation.Observation... events)throws Exception{
        Driver d=new Driver(wait,events);
        need(RootNavigation.select(d)==expected&&d.observed==observed&&d.clicks==clicks);
    }
    public static void main(String[] args)throws Exception{
        check(CLICKED,1,1,60,CLICKED);
        check(CLICKED,4,2,60,LIST_MISSING,ROW_MISSING,CLICK_REFUSED,CLICKED);
        check(CLICKED,3,1,60,STALE,STALE,CLICKED);
        check(CLICK_REFUSED,3,3,60,CLICK_REFUSED);
        check(LIST_MISSING,60,0,60,LIST_MISSING);
        check(ROW_MISSING,2,0,1,ROW_MISSING,ROW_MISSING,CLICKED);
        check(STALE,1,0,0,STALE,CLICKED);
        check(LIST_AMBIGUOUS,1,0,60,LIST_AMBIGUOUS,CLICKED);
        check(ROW_AMBIGUOUS,2,1,60,CLICK_REFUSED,ROW_AMBIGUOUS,CLICKED);
        check(NOT_ACTIONABLE,1,0,60,NOT_ACTIONABLE,CLICKED);
        check(WINDOW_CHANGED,2,1,60,CLICK_REFUSED,WINDOW_CHANGED,CLICKED);
        check(WINDOW_CHANGED,1,0,60,(RootNavigation.Observation)null,CLICKED);
        // A false click followed by disappeared drawer/row is not success.
        check(LIST_MISSING,2,1,1,CLICK_REFUSED,LIST_MISSING);
        // Refused clicks count across missing/stale observations, never reset.
        check(CLICK_REFUSED,5,3,60,CLICK_REFUSED,STALE,CLICK_REFUSED,ROW_MISSING,CLICK_REFUSED,CLICKED);
        System.out.println("14 exact-root bounded re-observation, actual click and fail-closed contracts passed.");
    }
}
