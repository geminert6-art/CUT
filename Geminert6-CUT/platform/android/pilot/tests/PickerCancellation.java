package org.geminert6.cut.colorpilot.qualification;

/** Test-side cancellation only. A real DocumentsUI Back can unwind its
 * folder stack rather than close the picker. Never navigate another app. */
final class PickerCancellation {
    static final int MAX_BACK_ACTIONS=6;
    enum Window { DOCUMENTSUI, TARGET, OTHER, UNAVAILABLE }
    enum Result { RETURNED, UNEXPECTED_WINDOW, BACK_REFUSED, EXHAUSTED }
    interface Driver {
        Window active();
        boolean backOnlyInDocumentsUi()throws Exception;
        Window observeAfterBack()throws Exception;
    }
    static Result cancel(Driver driver)throws Exception {
        for(int i=0;i<MAX_BACK_ACTIONS;i++){
            // Re-observe immediately before every action. A new foreground
            // target is success only after at least one actual Back.
            Window before=driver.active();
            if(before==Window.TARGET)return i>0?Result.RETURNED:Result.UNEXPECTED_WINDOW;
            if(before!=Window.DOCUMENTSUI)return Result.UNEXPECTED_WINDOW;
            if(!driver.backOnlyInDocumentsUi())return Result.BACK_REFUSED;
            Window after=driver.observeAfterBack();
            if(after==Window.TARGET)return Result.RETURNED;
            if(after!=Window.DOCUMENTSUI)return Result.UNEXPECTED_WINDOW;
        }
        return Result.EXHAUSTED;
    }
    private PickerCancellation(){}
}
