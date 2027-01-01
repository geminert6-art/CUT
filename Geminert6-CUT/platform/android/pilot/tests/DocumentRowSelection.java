package org.geminert6.cut.colorpilot.qualification;

import java.util.List;
import java.util.function.BiPredicate;

/** Pure test-side row selection policy. The UI supplies stable accessibility
 * node identity, not text, bounds, order, filenames or coordinates as identity. */
final class DocumentRowSelection {
    enum State { NONE, UNIQUE, AMBIGUOUS, NOT_ACTIONABLE }
    static final class Result<T>{
        final State state;final T target;
        Result(State s,T t){state=s;target=t;}
    }
    static final class Match<T>{
        final T list,row,action;final boolean rowAction;
        Match(T l,T r,boolean clickable,T a){list=l;row=r;rowAction=clickable;action=a;}
    }
    private static <T> Result<T> result(State s){return new Result<>(s,null);}
    static <T> Result<T> uniqueIdentity(List<T> items,BiPredicate<T,T> same){
        T only=null;
        for(T n:items){
            if(n==null)return result(State.NOT_ACTIONABLE);
            if(only==null)only=n;
            else if(!same.test(only,n))return result(State.AMBIGUOUS);
        }
        return only==null?result(State.NONE):new Result<>(State.UNIQUE,only);
    }
    static <T> Result<T> select(List<T> lists,List<Match<T>> matches,BiPredicate<T,T> same){
        Result<T> dir=uniqueIdentity(lists,same);if(dir.state!=State.UNIQUE)return dir;
        T row=null,action=null;boolean rowAction=false,missing=false;
        for(Match<T> m:matches){
            // A similarly named breadcrumb/drawer label is not a directory row.
            if(m.list==null||!same.test(dir.target,m.list))continue;
            if(m.row==null)return result(State.NOT_ACTIONABLE);
            if(row==null){row=m.row;rowAction=m.rowAction;}
            else if(!same.test(row,m.row)||rowAction!=m.rowAction)return result(State.AMBIGUOUS);
            // The row itself is the exact document action where clickable.
            if(!rowAction){
                if(m.action==null)missing=true;
                else if(action==null)action=m.action;
                else if(!same.test(action,m.action))return result(State.AMBIGUOUS);
            }
        }
        if(row==null)return result(State.NONE);
        if(rowAction)return new Result<>(State.UNIQUE,row);
        if(missing||action==null)return result(State.NOT_ACTIONABLE);
        return new Result<>(State.UNIQUE,action);
    }
    private DocumentRowSelection(){}
}
