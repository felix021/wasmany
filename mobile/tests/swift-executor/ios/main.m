#import <UIKit/UIKit.h>
#import <pthread.h>

typedef struct {
    uintptr_t identity;
    uintptr_t implementation;
} SwiftExecutor;

extern SwiftExecutor swift_task_getMainExecutor(void) __attribute__((swiftcall));
extern BOOL swift_task_isCurrentExecutor(SwiftExecutor) __attribute__((swiftcall));
extern void runSwiftExecutorChecks(void);

static UILabel *status;

int readExecutorState(void) {
    return (swift_task_isCurrentExecutor(swift_task_getMainExecutor()) ? 1 : 0) |
           (pthread_main_np() ? 2 : 0);
}

void reportExecutorResult(int code) {
    status.text = code == 0 ? @"Swift executor passed" : [NSString stringWithFormat:@"Swift executor error %d", code];
}

static void *checkWorker(void *result) {
    *(int *)result = readExecutorState();
    return NULL;
}

@interface ExecutorDelegate : UIResponder <UIApplicationDelegate>
@property(nonatomic, strong) UIWindow *window;
@end

@implementation ExecutorDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(16, 40, 358, 40)];
    status.text = @"Swift executor pending";
    [self.window addSubview:status];
    [self.window makeKeyAndVisible];
    pthread_t worker;
    int workerState = -1;
    if (pthread_create(&worker, NULL, checkWorker, &workerState) != 0) {
        reportExecutorResult(4);
        return YES;
    }
    pthread_join(worker, NULL);
    if (workerState != 0) {
        reportExecutorResult(5);
        return YES;
    }
    runSwiftExecutorChecks();
    return YES;
}
@end

int main(int argc, char **argv) {
    return UIApplicationMain(argc, argv, nil, NSStringFromClass(ExecutorDelegate.class));
}
