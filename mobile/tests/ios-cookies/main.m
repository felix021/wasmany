#import <UIKit/UIKit.h>

@interface CookieScreen : UIViewController
@property(nonatomic, strong) UILabel *status;
@end

@implementation CookieScreen
- (void)viewDidLoad {
    [super viewDidLoad];
    self.view.backgroundColor = UIColor.whiteColor;
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(20, 65, 330, 40)];
    self.status.text = @"Cookie test ready";
    [self.view addSubview:self.status];

    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(20, 115, 150, 40);
    [button setTitle:@"Run cookies" forState:UIControlStateNormal];
    [button addTarget:self action:@selector(runCookies) forControlEvents:UIControlEventTouchUpInside];
    [self.view addSubview:button];
}

- (void)runCookies {
    NSURL *url = [NSURL URLWithString:@"https://cookie.invalid/account/start"];
    NSHTTPCookieStorage *storage = NSHTTPCookieStorage.sharedHTTPCookieStorage;
    NSHTTPCookie *manual = [NSHTTPCookie cookieWithProperties:@{
        NSHTTPCookieName: @"built", NSHTTPCookieValue: @"value",
        NSHTTPCookieDomain: @"cookie.invalid", NSHTTPCookiePath: @"/account",
        NSHTTPCookieSecure: @YES
    }];
    if (!manual || !manual.secure || !manual.sessionOnly || ![manual.domain isEqualToString:@"cookie.invalid"]) {
        self.status.text = @"Construction failed";
        return;
    }
    [storage setCookie:manual];
    if ([storage cookiesForURL:url].count != 1) {
        self.status.text = @"Storage failed";
        return;
    }
    [storage deleteCookie:manual];

    NSArray *parsed = [NSHTTPCookie cookiesWithResponseHeaderFields:@{
        @"set-cookie": @"sample=parsed; Path=/account; HttpOnly"
    } forURL:url];
    NSHTTPCookie *example = parsed.firstObject;
    if (!example.HTTPOnly || ![example.path isEqualToString:@"/account"] ||
            ![[NSHTTPCookie requestHeaderFieldsWithCookies:parsed][@"Cookie"] isEqualToString:@"sample=parsed"]) {
        self.status.text = @"Header conversion failed";
        return;
    }

    NSURLSession *session = NSURLSession.sharedSession;
    [[session dataTaskWithURL:url completionHandler:^(NSData *data, NSURLResponse *response, NSError *error) {
        if (error || [storage cookiesForURL:url].count != 2) {
            self.status.text = @"Response cookies failed";
            return;
        }
        [self requestPath:@"reuse" session:session manual:NO disabled:NO completion:^{
            [self requestPath:@"manual" session:session manual:YES disabled:NO completion:^{
                [self requestPath:@"disabled" session:session manual:NO disabled:YES completion:^{
                    if ([storage cookiesForURL:url].count != 2) {
                        self.status.text = @"Disabled request stored cookies";
                        return;
                    }
                    NSURLSessionConfiguration *config = NSURLSessionConfiguration.ephemeralSessionConfiguration;
                    NSURLSession *isolated = [NSURLSession sessionWithConfiguration:config];
                    [self requestPath:@"isolated" session:isolated manual:NO disabled:NO completion:^{
                        self.status.text = [storage cookiesForURL:url].count == 2 ? @"Cookies passed" : @"Ephemeral leaked";
                    }];
                }];
            }];
        }];
    }] resume];
}

- (void)requestPath:(NSString *)path session:(NSURLSession *)session manual:(BOOL)manual
          disabled:(BOOL)disabled completion:(void (^)(void))completion {
    NSString *target = [@"https://cookie.invalid/account/" stringByAppendingString:path];
    NSMutableURLRequest *request = [NSMutableURLRequest requestWithURL:[NSURL URLWithString:target]];
    if (manual) [request setValue:@"custom=1" forHTTPHeaderField:@"cOoKiE"];
    request.HTTPShouldHandleCookies = !disabled;
    [[session dataTaskWithRequest:request completionHandler:^(NSData *data, NSURLResponse *response, NSError *error) {
        if (error) {
            self.status.text = @"Request failed";
            return;
        }
        completion();
    }] resume];
}
@end

@interface CookieApp : UIResponder <UIApplicationDelegate>
@property(nonatomic, strong) UIWindow *window;
@end
@implementation CookieApp
- (BOOL)application:(UIApplication *)application didFinishLaunchingWithOptions:(NSDictionary *)options {
    self.window = [[UIWindow alloc] initWithFrame:UIScreen.mainScreen.bounds];
    self.window.rootViewController = [CookieScreen new];
    [self.window makeKeyAndVisible];
    return YES;
}
@end

int main(int argc, char **argv) {
    @autoreleasepool {
        return UIApplicationMain(argc, argv, nil, NSStringFromClass(CookieApp.class));
    }
}
