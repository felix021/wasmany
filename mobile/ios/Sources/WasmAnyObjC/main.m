#import <UIKit/UIKit.h>
#import <WebKit/WebKit.h>
#import <CoreMotion/CoreMotion.h>
#import <CoreLocation/CoreLocation.h>
#include <stdlib.h>
#include "wasmany_core.h"

@interface WasmAnyViewController : UIViewController <WKNavigationDelegate, WKUIDelegate, CLLocationManagerDelegate>
@property (nonatomic, strong) WKWebView *webView;
@property (nonatomic, strong) NSURL *baseURL;
@property (nonatomic, assign) BOOL pageLoaded;
@property (nonatomic, strong) NSMutableArray<NSArray<NSString *> *> *pendingFiles;
@property (nonatomic, strong) CMMotionManager *motionManager;
@property (nonatomic, strong) CLLocationManager *locationManager;
- (void)openExternalPackageURL:(NSURL *)url;
@end

@implementation WasmAnyViewController

- (UIStatusBarStyle)preferredStatusBarStyle {
    return UIStatusBarStyleLightContent;
}

- (void)viewDidLoad {
    [super viewDidLoad];
    self.pendingFiles = [NSMutableArray array];
    UIColor *bg = [UIColor colorWithRed:7.0/255.0 green:11.0/255.0 blue:20.0/255.0 alpha:1.0];
    self.view.backgroundColor = bg;

    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    cfg.allowsInlineMediaPlayback = YES;
    cfg.mediaTypesRequiringUserActionForPlayback = WKAudiovisualMediaTypeNone;
    cfg.preferences.javaScriptCanOpenWindowsAutomatically = YES;

    self.webView = [[WKWebView alloc] initWithFrame:CGRectZero configuration:cfg];
    if (@available(iOS 16.4, *)) {
        self.webView.inspectable = YES;
    }
    self.webView.translatesAutoresizingMaskIntoConstraints = NO;
    self.webView.opaque = NO;
    self.webView.backgroundColor = bg;
    self.webView.scrollView.backgroundColor = bg;
    self.webView.navigationDelegate = self;
    self.webView.UIDelegate = self;
    [self.view addSubview:self.webView];

    [NSLayoutConstraint activateConstraints:@[
        [self.webView.topAnchor constraintEqualToAnchor:self.view.safeAreaLayoutGuide.topAnchor],
        [self.webView.bottomAnchor constraintEqualToAnchor:self.view.bottomAnchor],
        [self.webView.leadingAnchor constraintEqualToAnchor:self.view.leadingAnchor],
        [self.webView.trailingAnchor constraintEqualToAnchor:self.view.trailingAnchor],
    ]];

    [self startLocalEngine];
}

- (void)startLocalEngine {
    NSString *resPath = [[NSBundle mainBundle] resourcePath] ?: @"";
    NSString *webDir = [resPath stringByAppendingPathComponent:@"web"];
    NSString *inboxDir = [NSTemporaryDirectory() stringByAppendingPathComponent:@"wasmany-inbox"];
    [[NSFileManager defaultManager] createDirectoryAtPath:inboxDir
                              withIntermediateDirectories:YES
                                               attributes:nil
                                                    error:nil];

    int port = WasmAnyStartLocalServer((char *)webDir.UTF8String, (char *)inboxDir.UTF8String);
    if (port <= 0) {
        NSString *html = [NSString stringWithFormat:
            @"<html><body style='background:#070b14;color:#f87171;font-family:-apple-system;padding:32px;'>"
             "<h3>Failed to start WasmAny local engine</h3><p>webDir: %@</p></body></html>", webDir];
        [self.webView loadHTMLString:html baseURL:nil];
        return;
    }

    NSString *urlStr = [NSString stringWithFormat:@"http://127.0.0.1:%d/", port];
    NSLog(@"[WasmAny] WASMANY_READY %@", urlStr);
    self.baseURL = [NSURL URLWithString:urlStr];
    [self.webView loadRequest:[NSURLRequest requestWithURL:self.baseURL]];
}

- (void)openExternalPackageURL:(NSURL *)url {
    if (!url) return;
    BOOL accessed = [url startAccessingSecurityScopedResource];

    NSString *name = url.lastPathComponent;
    if (name.length == 0) name = @"app.apk";
    NSString *inboxDir = [NSTemporaryDirectory() stringByAppendingPathComponent:@"wasmany-inbox"];
    [[NSFileManager defaultManager] createDirectoryAtPath:inboxDir
                              withIntermediateDirectories:YES
                                               attributes:nil
                                                    error:nil];
    NSString *suffix = name.pathExtension.lowercaseString;
    NSString *ext = [@[@"ipa", @"hap", @"hpa", @"app", @"aab"] containsObject:suffix]
        ? [@"." stringByAppendingString:suffix] : @".apk";
    NSString *dstPath = [inboxDir stringByAppendingPathComponent:
        [[[NSUUID UUID] UUIDString] stringByAppendingString:ext]];
    NSURL *dstURL = [NSURL fileURLWithPath:dstPath];

    NSError *err = nil;
    [[NSFileManager defaultManager] removeItemAtURL:dstURL error:nil];
    BOOL copied = [[NSFileManager defaultManager] copyItemAtURL:url toURL:dstURL error:&err];
    if (accessed) {
        [url stopAccessingSecurityScopedResource];
    }
    if (!copied) return;

    char *regPathC = WasmAnyRegisterLocalFile((char *)name.UTF8String, (char *)dstPath.UTF8String);
    if (!regPathC) return;
    NSString *regPath = [NSString stringWithUTF8String:regPathC];
    free(regPathC);

    [self.pendingFiles addObject:@[regPath, name]];
    [self flushPendingFiles];
}

- (void)flushPendingFiles {
    if (!self.pageLoaded || self.pendingFiles.count == 0) return;
    NSArray<NSArray<NSString *> *> *items = [self.pendingFiles copy];
    [self.pendingFiles removeAllObjects];
    for (NSArray<NSString *> *pair in items) {
        NSString *u = [pair[0] stringByReplacingOccurrencesOfString:@"'" withString:@"\\'"];
        NSString *n = [pair[1] stringByReplacingOccurrencesOfString:@"'" withString:@"\\'"];
        NSString *js = [NSString stringWithFormat:
            @"window.__wasmanyOpenLocalURL && window.__wasmanyOpenLocalURL('%@','%@');", u, n];
        [self.webView evaluateJavaScript:js completionHandler:nil];
    }
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    self.pageLoaded = YES;
    [self flushPendingFiles];
    [self startNativeHardwarePassthrough];
}

- (void)startNativeHardwarePassthrough {
    if (!self.motionManager) {
        self.motionManager = [[CMMotionManager alloc] init];
        if (self.motionManager.isDeviceMotionAvailable) {
            self.motionManager.deviceMotionUpdateInterval = 0.05;
            __weak typeof(self) weakSelf = self;
            [self.motionManager startDeviceMotionUpdatesToQueue:[NSOperationQueue mainQueue]
                                                    withHandler:^(CMDeviceMotion *m, NSError *err) {
                if (!m || err || !weakSelf.pageLoaded) return;
                double ax = (m.gravity.x + m.userAcceleration.x) * 9.80665;
                double ay = (m.gravity.y + m.userAcceleration.y) * 9.80665;
                double az = (m.gravity.z + m.userAcceleration.z) * 9.80665;
                NSString *js = [NSString stringWithFormat:
                    @"window.__wasmanyNativeSensor && window.__wasmanyNativeSensor({accel:[%.4f,%.4f,%.4f],gravity:[%.4f,%.4f,%.4f],linearAccel:[%.4f,%.4f,%.4f],gyro:[%.4f,%.4f,%.4f],magnet:[0,0,0],rotationVec:[0,0,0,1],orientation:[%.2f,%.2f,%.2f],lightLux:300,proximityCm:5,pressureHpa:1013.25});",
                    ax, ay, az,
                    m.gravity.x*9.80665, m.gravity.y*9.80665, m.gravity.z*9.80665,
                    m.userAcceleration.x*9.80665, m.userAcceleration.y*9.80665, m.userAcceleration.z*9.80665,
                    m.rotationRate.x, m.rotationRate.y, m.rotationRate.z,
                    m.attitude.yaw*57.2958, m.attitude.pitch*57.2958, m.attitude.roll*57.2958];
                [weakSelf.webView evaluateJavaScript:js completionHandler:nil];
            }];
        }
    }
    if (!self.locationManager) {
        self.locationManager = [[CLLocationManager alloc] init];
        self.locationManager.delegate = self;
        [self.locationManager startUpdatingLocation];
    }
}

- (void)locationManager:(CLLocationManager *)manager didUpdateLocations:(NSArray<CLLocation *> *)locations {
    CLLocation *loc = locations.lastObject;
    if (!loc || !self.pageLoaded) return;
    NSString *js = [NSString stringWithFormat:
        @"window.__wasmanyNativeLocation && window.__wasmanyNativeLocation({latitude:%.6f,longitude:%.6f,altitude:%.2f,accuracy:%.2f,speed:%.2f,bearing:%.2f});",
        loc.coordinate.latitude, loc.coordinate.longitude, loc.altitude, loc.horizontalAccuracy,
        loc.speed >= 0 ? loc.speed : 0.0, loc.course >= 0 ? loc.course : 0.0];
    [self.webView evaluateJavaScript:js completionHandler:nil];
}

- (WKWebView *)webView:(WKWebView *)webView
createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
   forNavigationAction:(WKNavigationAction *)navigationAction
        windowFeatures:(WKWindowFeatures *)windowFeatures {
    if (navigationAction.targetFrame == nil && navigationAction.request.URL != nil) {
        [webView loadRequest:navigationAction.request];
    }
    return nil;
}

@end

@interface WasmAnySceneDelegate : UIResponder <UIWindowSceneDelegate>
@property (nonatomic, strong) UIWindow *window;
@property (nonatomic, strong) WasmAnyViewController *rootVC;
@end

@implementation WasmAnySceneDelegate

- (void)scene:(UIScene *)scene
willConnectToSession:(UISceneSession *)session
      options:(UISceneConnectionOptions *)connectionOptions {
    if (![scene isKindOfClass:[UIWindowScene class]]) return;
    UIWindowScene *windowScene = (UIWindowScene *)scene;
    self.rootVC = [[WasmAnyViewController alloc] init];
    self.window = [[UIWindow alloc] initWithWindowScene:windowScene];
    self.window.rootViewController = self.rootVC;
    [self.window makeKeyAndVisible];
    for (UIOpenURLContext *ctx in connectionOptions.URLContexts) {
        if (ctx.URL) {
            [self.rootVC openExternalPackageURL:ctx.URL];
        }
    }
}

- (void)scene:(UIScene *)scene openURLContexts:(NSSet<UIOpenURLContext *> *)URLContexts {
    for (UIOpenURLContext *ctx in URLContexts) {
        if (ctx.URL) {
            [self.rootVC openExternalPackageURL:ctx.URL];
        }
    }
}

@end

@interface WasmAnyAppDelegate : UIResponder <UIApplicationDelegate>
@end

@implementation WasmAnyAppDelegate

- (UISceneConfiguration *)application:(UIApplication *)application
configurationForConnectingSceneSession:(UISceneSession *)connectingSceneSession
                              options:(UISceneConnectionOptions *)options {
    UISceneConfiguration *cfg = [[UISceneConfiguration alloc] initWithName:@"Default Configuration"
                                                              sessionRole:connectingSceneSession.role];
    cfg.delegateClass = [WasmAnySceneDelegate class];
    return cfg;
}

- (void)applicationWillTerminate:(UIApplication *)application {
    WasmAnyStopLocalServer();
}

@end

int main(int argc, char *argv[]) {
    @autoreleasepool {
        return UIApplicationMain(argc, argv, nil, NSStringFromClass([WasmAnyAppDelegate class]));
    }
}
