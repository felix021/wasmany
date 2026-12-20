#import <UIKit/UIKit.h>

extern void runSwiftCollectionBridge(const void *);
static UILabel *status;

void reportBridgeResult(int code) {
    status.text = code == 0 ? @"Swift bridge passed" : [NSString stringWithFormat:@"Swift bridge error %d", code];
}

@interface BridgeDelegate : UIResponder <UIApplicationDelegate>
@property(nonatomic, strong) UIWindow *window;
@end

@implementation BridgeDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(16, 40, 358, 40)];
    status.text = @"Swift bridge pending";
    [self.window addSubview:status];
    [self.window makeKeyAndVisible];
    NSArray *values = @[@"bridge", @"Collection bridge 中文文字"];
    runSwiftCollectionBridge((__bridge const void *)values);
    return YES;
}
@end

int main(int argc, char **argv) {
    return UIApplicationMain(argc, argv, nil, NSStringFromClass(BridgeDelegate.class));
}
