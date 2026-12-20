#import <UIKit/UIKit.h>
#import <WebKit/WebKit.h>

extern int runSwiftRequest(const void *resource, const void *request);
static WKWebView *web;
static NSURL *resource;

int verifySwiftRequest(const void *value, NSUInteger policy, double timeout) {
    NSURLRequest *request = (__bridge NSURLRequest *)value;
    BOOL headers = policy == NSURLRequestReturnCacheDataElseLoad
        ? [[request valueForHTTPHeaderField:@"X-Bridge"] isEqualToString:@"original"]
        : [request.HTTPMethod isEqualToString:@"GET"];
    return [request.URL.absoluteString isEqualToString:resource.absoluteString] &&
        request.cachePolicy == policy && request.timeoutInterval == timeout && headers;
}

void mutateSourceRequest(const void *value) {
    NSMutableURLRequest *request = (__bridge NSMutableURLRequest *)value;
    request.URL = nil;
    request.timeoutInterval = 50;
    request.cachePolicy = NSURLRequestUseProtocolCachePolicy;
    [request setValue:@"updated" forHTTPHeaderField:@"X-Bridge"];
}

void loadSwiftRequest(const void *value) {
    [web loadRequest:(__bridge NSURLRequest *)value];
}

@interface RequestDelegate : UIResponder <UIApplicationDelegate>
@property(nonatomic, strong) UIWindow *window;
@end

@implementation RequestDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    UILabel *status = [[UILabel alloc] initWithFrame:CGRectMake(16, 40, 358, 40)];
    [self.window addSubview:status];
    web = [[WKWebView alloc] initWithFrame:CGRectMake(0, 100, 390, 744) configuration:[WKWebViewConfiguration new]];
    [self.window addSubview:web];
    [self.window makeKeyAndVisible];
    NSBundle *bundle = [NSBundle mainBundle];
    resource = [bundle URLForResource:@"bridge space %20 # 中文" withExtension:@"html"];
    NSURL *directory = [bundle resourceURL];
    NSURL *appended = [directory URLByAppendingPathComponent:@"bridge space %20 # 中文.html"];
    NSURL *byPath = [NSURL fileURLWithPath:resource.path isDirectory:NO];
    NSData *bytes = [NSData dataWithContentsOfURL:appended options:0 error:NULL];
    if (bytes.length == 0 || ![resource.absoluteString isEqualToString:appended.absoluteString] ||
        ![resource.absoluteString isEqualToString:byPath.absoluteString]) {
        status.text = @"Bundle file URL error";
        return YES;
    }
    NSMutableURLRequest *request = [[NSMutableURLRequest alloc] initWithURL:resource
        cachePolicy:NSURLRequestReturnCacheDataElseLoad timeoutInterval:45.5];
    [request setValue:@"original" forHTTPHeaderField:@"X-Bridge"];
    int code = runSwiftRequest((__bridge const void *)resource, (__bridge const void *)request);
    status.text = code == 0 ? @"Swift request passed" : [NSString stringWithFormat:@"Swift request error %d", code];
    return YES;
}
@end

int main(int argc, char **argv) {
    return UIApplicationMain(argc, argv, nil, NSStringFromClass(RequestDelegate.class));
}
