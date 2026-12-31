#import "CoreBridge.h"
@import Cutnative;

static CUTReply *reply(id value, NSError *error) {
    return error || !value ? @{@"error":error.localizedDescription ?: @"Private CUT core operation failed."} : @{@"value":value};
}
#define STORE CutnativeStore *s=(CutnativeStore *)store; NSError *e=nil; if (![s isKindOfClass:CutnativeStore.class]) return reply(nil,nil)
#define PROJECT CutnativeProject *p=(CutnativeProject *)project; NSError *e=nil; if (![p isKindOfClass:CutnativeProject.class]) return reply(nil,nil)
#define VALUE(expr) do { id value=(expr); return reply(value,e); } while(0)
#define SUCCESS(expr) do { BOOL ok=(expr); return reply(ok?@YES:nil,e); } while(0)
CUTReply *CUTStoreOpen(NSString *privateRoot){NSError *e=nil;VALUE(CutnativeOpenStore(privateRoot,&e));}
CUTReply *CUTStoreList(NSObject *store){STORE; VALUE([s list:&e]);}
CUTReply *CUTStoreCreate(NSObject *store,NSString *title){STORE;VALUE([s create:title error:&e]);}
CUTReply *CUTStoreProject(NSObject *store,NSString *localID){STORE;VALUE([s open:localID error:&e]);}
CUTReply *CUTStoreStage(NSObject *store,BOOL output){STORE;VALUE([s makeStage:output error:&e]);}
CUTReply *CUTStoreRemoveStage(NSObject *store,NSString *path){STORE;SUCCESS([s removeStage:path error:&e]);}
CUTReply *CUTStoreStageDigest(NSObject *store,NSString *path){STORE;VALUE([s stageDigest:path error:&e]);}
CUTReply *CUTStoreSweep(NSObject *store,NSString *keep){STORE;SUCCESS([s sweepStages:keep error:&e]);}
CUTReply *CUTStoreImport(NSObject *store,NSString *path){STORE;VALUE([s importPackage:path error:&e]);}
CUTReply *CUTProjectState(NSObject *project){PROJECT;VALUE([p state:&e]);}
CUTReply *CUTProjectDocument(NSObject *project){PROJECT;VALUE([p document:&e]);}
CUTReply *CUTProjectOriginal(NSObject *project,NSString *assetID){PROJECT;VALUE([p original:assetID error:&e]);}
CUTReply *CUTProjectAddVideo(NSObject *project,NSString *stage,NSString *label,NSString *proofJSON){PROJECT;SUCCESS([p addVideo:stage label:label proofJSON:proofJSON error:&e]);}
CUTReply *CUTProjectTrim(NSObject *project,NSString *clip,int64_t first,int64_t last){PROJECT;SUCCESS([p trim:clip a:first b:last error:&e]);}
CUTReply *CUTProjectSplit(NSObject *project,NSString *clip,int64_t frame){PROJECT;SUCCESS([p split:clip n:frame error:&e]);}
CUTReply *CUTProjectReorder(NSObject *project,NSString *clip,long index){PROJECT;SUCCESS([p reorder:clip index:index error:&e]);}
CUTReply *CUTProjectAudio(NSObject *project,NSString *clip,BOOL muted,long gain){PROJECT;SUCCESS([p audio:clip muted:muted mdb:gain error:&e]);}
CUTReply *CUTProjectRemove(NSObject *project,NSString *clip){PROJECT;SUCCESS([p remove:clip error:&e]);}
CUTReply *CUTProjectUndo(NSObject *project){PROJECT;SUCCESS([p undo:&e]);}
CUTReply *CUTProjectRedo(NSObject *project){PROJECT;SUCCESS([p redo:&e]);}
CUTReply *CUTProjectPack(NSObject *project,NSString *output){PROJECT;SUCCESS([p pack:output error:&e]);}
CUTReply *CUTProjectPlan(NSObject *project){PROJECT;VALUE([p plan:&e]);}
CUTReply *CUTProjectAdmit(NSObject *project,NSString *proofJSON){PROJECT;VALUE([p admit:proofJSON error:&e]);}
CUTReply *CUTProjectVerify(NSObject *project,NSString *revision,int64_t frames,int64_t samples){PROJECT;SUCCESS([p verifyOutput:revision frames:frames samples:samples error:&e]);}
