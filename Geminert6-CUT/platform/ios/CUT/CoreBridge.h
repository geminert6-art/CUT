#import <Foundation/Foundation.h>
NS_ASSUME_NONNULL_BEGIN
// Stable Objective-C shim around real generated gomobile API. Only native
// application code calls it; no arbitrary JS paths or commands are exposed.
typedef NSDictionary<NSString *, id> CUTReply;
CUTReply *CUTStoreOpen(NSString *privateRoot);
CUTReply *CUTStoreList(NSObject *store);
CUTReply *CUTStoreCreate(NSObject *store, NSString *title);
CUTReply *CUTStoreProject(NSObject *store, NSString *localID);
CUTReply *CUTStoreStage(NSObject *store, BOOL output);
CUTReply *CUTStoreRemoveStage(NSObject *store, NSString *path);
CUTReply *CUTStoreStageDigest(NSObject *store, NSString *path);
CUTReply *CUTStoreSweep(NSObject *store, NSString *keep);
CUTReply *CUTStoreImport(NSObject *store, NSString *path);
CUTReply *CUTProjectState(NSObject *project);
CUTReply *CUTProjectDocument(NSObject *project);
CUTReply *CUTProjectOriginal(NSObject *project, NSString *assetID);
CUTReply *CUTProjectAddVideo(NSObject *project, NSString *stage, NSString *label, NSString *proofJSON);
CUTReply *CUTProjectTrim(NSObject *project, NSString *clip, int64_t first, int64_t last);
CUTReply *CUTProjectSplit(NSObject *project, NSString *clip, int64_t frame);
CUTReply *CUTProjectReorder(NSObject *project, NSString *clip, long index);
CUTReply *CUTProjectAudio(NSObject *project, NSString *clip, BOOL muted, long gain);
CUTReply *CUTProjectRemove(NSObject *project, NSString *clip);
CUTReply *CUTProjectUndo(NSObject *project);
CUTReply *CUTProjectRedo(NSObject *project);
CUTReply *CUTProjectPack(NSObject *project, NSString *output);
CUTReply *CUTProjectPlan(NSObject *project);
CUTReply *CUTProjectAdmit(NSObject *project, NSString *proofJSON);
CUTReply *CUTProjectVerify(NSObject *project, NSString *revision, int64_t frames, int64_t samples);
NS_ASSUME_NONNULL_END
