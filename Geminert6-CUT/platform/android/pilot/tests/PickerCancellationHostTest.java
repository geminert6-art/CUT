package org.geminert6.cut.colorpilot.qualification;

import java.util.ArrayDeque;
import java.util.Arrays;
import java.util.Deque;
import static org.geminert6.cut.colorpilot.qualification.PickerCancellation.Window.*;
import static org.geminert6.cut.colorpilot.qualification.PickerCancellation.Result.*;

/** Deterministic window-sequence tests, no platform UI or injected picker. */
public final class PickerCancellationHostTest {
    private static final class Model implements PickerCancellation.Driver{
        PickerCancellation.Window current;
        final Deque<PickerCancellation.Window> after;
        int presses,observed;boolean refuse,changedBeforeNextBack;
        Model(PickerCancellation.Window first,PickerCancellation.Window... sequence){
            current=first;after=new ArrayDeque<>(Arrays.asList(sequence));
        }
        public PickerCancellation.Window active(){
            if(changedBeforeNextBack&&observed>0)return TARGET;
            return current;
        }
        public boolean backOnlyInDocumentsUi(){
            if(current!=DOCUMENTSUI)throw new AssertionError("Back attempted outside DocumentsUI");
            presses++;return !refuse;
        }
        public PickerCancellation.Window observeAfterBack(){
            observed++;if(!after.isEmpty())current=after.removeFirst();return current;
        }
    }
    private static void check(Model m,PickerCancellation.Result expected,int attempts)throws Exception{
        if(PickerCancellation.cancel(m)!=expected||m.presses!=attempts)throw new AssertionError("guarded cancel contract");
    }
    public static void main(String[] args)throws Exception {
        check(new Model(DOCUMENTSUI,TARGET),RETURNED,1);
        check(new Model(DOCUMENTSUI,DOCUMENTSUI,TARGET),RETURNED,2);
        check(new Model(DOCUMENTSUI,DOCUMENTSUI,DOCUMENTSUI,TARGET),RETURNED,3);
        check(new Model(DOCUMENTSUI),EXHAUSTED,PickerCancellation.MAX_BACK_ACTIONS);
        check(new Model(OTHER),UNEXPECTED_WINDOW,0);
        check(new Model(UNAVAILABLE),UNEXPECTED_WINDOW,0);
        check(new Model(TARGET),UNEXPECTED_WINDOW,0);
        check(new Model(DOCUMENTSUI,OTHER),UNEXPECTED_WINDOW,1);
        check(new Model(DOCUMENTSUI,UNAVAILABLE),UNEXPECTED_WINDOW,1);
        Model refused=new Model(DOCUMENTSUI);refused.refuse=true;check(refused,BACK_REFUSED,1);
        Model intervening=new Model(DOCUMENTSUI,DOCUMENTSUI);intervening.changedBeforeNextBack=true;check(intervening,RETURNED,1);
        System.out.println("11 guarded nested picker cancellation, refusal, unexpected window and bounded Back tests passed.");
    }
}
