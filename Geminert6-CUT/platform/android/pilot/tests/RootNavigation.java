package org.geminert6.cut.colorpilot.qualification;

/** Test-only finite re-observation policy for the exact real Downloads row.
 * A retry must reacquire the active system window and structurally identified
 * row; missing or ambiguous nodes and a rejected click are never accepted. */
final class RootNavigation {
    static final int MAX_OBSERVATIONS=60,MAX_REFUSED_CLICKS=3;
    enum Observation { CLICKED, LIST_MISSING, ROW_MISSING, LIST_AMBIGUOUS,
        ROW_AMBIGUOUS, NOT_ACTIONABLE, STALE, CLICK_REFUSED, WINDOW_CHANGED }
    interface Driver {
        Observation observeAndClick()throws Exception;
        boolean waitForReobserve();
    }
    static Observation select(Driver d)throws Exception{
        int refused=0;
        for(int i=0;i<MAX_OBSERVATIONS;i++){
            Observation result=d.observeAndClick();
            if(result==null)return Observation.WINDOW_CHANGED;
            switch(result){
                case CLICKED:
                case LIST_AMBIGUOUS:
                case ROW_AMBIGUOUS:
                case NOT_ACTIONABLE:
                case WINDOW_CHANGED:return result;
                case CLICK_REFUSED:
                    if(++refused>=MAX_REFUSED_CLICKS)return result;
                    break;
                case LIST_MISSING:
                case ROW_MISSING:
                case STALE:break;
                default:throw new AssertionError("root navigation contract");
            }
            if(i==MAX_OBSERVATIONS-1||!d.waitForReobserve())return result;
        }
        throw new AssertionError("root navigation bound");
    }
    private RootNavigation(){}
}
