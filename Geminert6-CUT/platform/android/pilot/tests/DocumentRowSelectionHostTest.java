package org.geminert6.cut.colorpilot.qualification;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.function.BiPredicate;

/** No Android device, no picker injection. Deterministic structural identities. */
public final class DocumentRowSelectionHostTest {
    private static final class Node{
        final int window,source;final String label;
        Node(int w,int s,String l){window=w;source=s;label=l;}
    }
    private static final BiPredicate<Node,Node> SAME=(a,b)->a.window==b.window&&a.source==b.source;
    private static void need(boolean v){if(!v)throw new AssertionError("document row identity contract");}
    private static DocumentRowSelection.Match<Node> m(Node list,Node row,boolean clickable,Node action){
        return new DocumentRowSelection.Match<>(list,row,clickable,action);
    }
    private static void check(List<Node> lists,List<DocumentRowSelection.Match<Node>> matches,DocumentRowSelection.State state,Node target){
        DocumentRowSelection.Result<Node> r=DocumentRowSelection.select(lists,matches,SAME);
        need(r.state==state&&(target==null?r.target==null:r.target!=null&&SAME.test(target,r.target)));
    }
    public static void main(String[] args){
        Node l=new Node(1,1,"Documents list"),lcopy=new Node(1,1,"Documents list");
        Node row=new Node(1,2,"same name"),rowcopy=new Node(1,2,"same name");
        Node distinct=new Node(1,3,"same name"),otherWindow=new Node(2,2,"same name");
        Node action=new Node(1,4,"same name"),actioncopy=new Node(1,4,"same name"),otherAction=new Node(1,5,"same name");
        Node breadcrumb=new Node(1,6,"same name"),secondList=new Node(1,7,"Documents list");
        List<Node> one=Collections.singletonList(l);
        // Same exact document row, repeated text/description and a same-name
        // breadcrumb outside the directory list are not three different files.
        check(Arrays.asList(l,lcopy),Arrays.asList(m(l,row,true,null),m(lcopy,rowcopy,true,null),m(null,breadcrumb,true,null)),
                DocumentRowSelection.State.UNIQUE,row);
        check(one,Arrays.asList(m(l,row,false,action),m(l,rowcopy,false,actioncopy)),DocumentRowSelection.State.UNIQUE,action);
        // Same text is irrelevant to identity; distinct row, other window,
        // second list, incompatible actions or stale inconsistent state refuse.
        check(one,Arrays.asList(m(l,row,true,null),m(l,distinct,true,null)),DocumentRowSelection.State.AMBIGUOUS,null);
        check(one,Arrays.asList(m(l,row,true,null),m(l,otherWindow,true,null)),DocumentRowSelection.State.AMBIGUOUS,null);
        check(Arrays.asList(l,secondList),Arrays.asList(m(l,row,true,null),m(secondList,distinct,true,null)),DocumentRowSelection.State.AMBIGUOUS,null);
        check(one,Arrays.asList(m(l,row,false,action),m(l,rowcopy,false,otherAction)),DocumentRowSelection.State.AMBIGUOUS,null);
        check(one,Arrays.asList(m(l,row,true,null),m(l,rowcopy,false,action)),DocumentRowSelection.State.AMBIGUOUS,null);
        check(one,Arrays.asList(m(l,row,false,action),m(l,rowcopy,false,null)),DocumentRowSelection.State.NOT_ACTIONABLE,null);
        check(one,Collections.singletonList(m(null,breadcrumb,true,null)),DocumentRowSelection.State.NONE,null);
        check(one,Collections.singletonList(m(secondList,distinct,true,null)),DocumentRowSelection.State.NONE,null);
        check(Collections.emptyList(),Collections.singletonList(m(l,row,true,null)),DocumentRowSelection.State.NONE,null);
        // Sidebar root selection is the same structural identity policy,
        // with only direct clickable root rows supplied, no descendant action.
        Node sidebar=new Node(1,10,"roots_list"),sidebarCopy=new Node(1,10,"roots_list");
        Node down=new Node(1,11,"Downloads"),downCopy=new Node(1,11,"Downloads");
        Node dirList=new Node(1,12,"dir_list"),dirDownloads=new Node(1,13,"Downloads");
        Node otherRoot=new Node(1,14,"Downloads"),icon=new Node(1,15,"action icon");
        List<Node> side=Collections.singletonList(sidebar);
        check(Arrays.asList(sidebar,sidebarCopy),Arrays.asList(m(sidebar,down,true,null),m(sidebarCopy,downCopy,true,null),m(dirList,dirDownloads,true,null)),
            DocumentRowSelection.State.UNIQUE,down);
        check(side,Collections.singletonList(m(dirList,dirDownloads,true,null)),DocumentRowSelection.State.NONE,null);
        check(side,Arrays.asList(m(sidebar,down,true,null),m(sidebar,otherRoot,true,null)),DocumentRowSelection.State.AMBIGUOUS,null);
        check(side,Arrays.asList(m(sidebar,down,true,null),m(sidebar,new Node(2,11,"Downloads"),true,null)),DocumentRowSelection.State.AMBIGUOUS,null);
        // The actual direct row is authoritative, never the accessory.
        check(side,Collections.singletonList(m(sidebar,down,true,icon)),DocumentRowSelection.State.UNIQUE,down);
        check(side,Collections.singletonList(m(sidebar,down,false,null)),DocumentRowSelection.State.NOT_ACTIONABLE,null);
        System.out.println("17 exact document/sidebar identities, distinct rows/windows/lists/actions and missing or out-of-list selection contracts passed.");
    }
}
