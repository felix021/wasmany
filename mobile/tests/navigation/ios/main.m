#import <UIKit/UIKit.h>

static NSMutableArray<NSString *> *events;

@interface Page : UIViewController
@property(nonatomic, strong) UILabel *status;
@property(nonatomic, strong) UILabel *trace;
@property(nonatomic, strong) UITextField *draft;
@property(nonatomic) NSInteger count;
- (instancetype)initWithName:(NSString *)name;
@end

static Page *visiblePage(UIViewController *current) {
    while (current) {
        if (current.presentedViewController) {
            current = current.presentedViewController;
        } else if ([current isKindOfClass:UINavigationController.class]) {
            current = ((UINavigationController *)current).topViewController;
        } else {
            return (Page *)current;
        }
    }
    return nil;
}

@implementation Page
- (instancetype)initWithName:(NSString *)name {
    self = [super initWithNibName:nil bundle:nil];
    if (self) self.title = name;
    return self;
}
- (void)record:(NSString *)event {
    if (events.count == 32) [events removeObjectAtIndex:0];
    [events addObject:[NSString stringWithFormat:@"%@%@", self.title, event]];
}
- (void)button:(NSString *)title action:(SEL)action {
    UIButton *b = [UIButton buttonWithType:UIButtonTypeSystem];
    b.frame = CGRectMake(22, 141, 220, 44);
    [b setTitle:title forState:UIControlStateNormal];
    [b setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [b addTarget:self action:action forControlEvents:UIControlEventTouchUpInside];
    [self.view addSubview:b];
}
- (void)navigationButton:(NSString *)title action:(SEL)action {
    self.navigationItem.rightBarButtonItem = [[UIBarButtonItem alloc]
        initWithTitle:title style:UIBarButtonItemStylePlain target:self action:action];
}
- (void)viewDidLoad {
    [super viewDidLoad];
    self.view.backgroundColor = UIColor.whiteColor;
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(22, 71, 340, 42)];
    self.trace = [[UILabel alloc] initWithFrame:CGRectMake(22, 265, 345, 146)];
    self.trace.numberOfLines = 0;
    [self.view addSubview:self.status];
    [self.view addSubview:self.trace];

    if ([self.title isEqualToString:@"Home"]) {
        self.status.text = @"Count 0";
        [self navigationButton:@"Add" action:@selector(add:)];
        [self button:@"Open detail" action:@selector(openDetail:)];
    } else if ([self.title isEqualToString:@"Detail"]) {
        self.status.text = @"Detail ready";
        [self navigationButton:@"Present" action:@selector(presentSheet:)];
        self.navigationItem.leftBarButtonItem = [[UIBarButtonItem alloc]
            initWithTitle:@"Home" style:UIBarButtonItemStylePlain target:self action:@selector(returnHome:)];
        self.draft = [[UITextField alloc] initWithFrame:CGRectMake(22, 141, 320, 44)];
        self.draft.borderStyle = UITextBorderStyleRoundedRect;
        self.draft.placeholder = @"Draft";
        self.draft.text = @"Initial draft";
        [self.view addSubview:self.draft];
    } else if ([self.title isEqualToString:@"Sheet"]) {
        self.status.text = @"Sheet ready";
        self.navigationItem.rightBarButtonItem = [[UIBarButtonItem alloc]
            initWithBarButtonSystemItem:UIBarButtonSystemItemClose target:self action:@selector(close:)];
        [self button:@"Nest" action:@selector(nest:)];
    } else if ([self.title isEqualToString:@"Nested"]) {
        self.status.text = @"Nested ready";
        [self navigationButton:@"Close" action:@selector(close:)];
        [self button:@"Confirm" action:@selector(confirm:)];
    } else {
        self.status.text = @"Confirmation ready";
        [self button:@"Done" action:@selector(close:)];
    }
}
- (void)viewWillAppear:(BOOL)animated { [super viewWillAppear:animated]; [self record:@"W+"]; }
- (void)viewWillDisappear:(BOOL)animated { [super viewWillDisappear:animated]; [self record:@"W-"]; }
- (void)viewDidDisappear:(BOOL)animated { [super viewDidDisappear:animated]; [self record:@"D-"]; }
- (void)viewDidAppear:(BOOL)animated {
    [super viewDidAppear:animated];
    [self record:@"D+"];
    self.trace.text = [events componentsJoinedByString:@" "];
}
- (void)add:(UIBarButtonItem *)sender {
    self.count++;
    self.status.text = [NSString stringWithFormat:@"Count %ld", (long)self.count];
}
- (void)openDetail:(UIButton *)sender {
    [self.navigationController pushViewController:[[Page alloc] initWithName:@"Detail"] animated:YES];
}
- (void)returnHome:(UIBarButtonItem *)sender {
    [self.navigationController popToRootViewControllerAnimated:YES];
}
- (void)presentSheet:(UIBarButtonItem *)sender {
    UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:[[Page alloc] initWithName:@"Sheet"]];
    nav.modalPresentationStyle = UIModalPresentationFullScreen;
    [self presentViewController:nav animated:YES completion:^ {
        ((Page *)nav.topViewController).status.text = @"Sheet shown";
    }];
}
- (void)nest:(UIButton *)sender {
    [self.navigationController pushViewController:[[Page alloc] initWithName:@"Nested"] animated:YES];
}
- (void)confirm:(UIButton *)sender {
    Page *confirmation = [[Page alloc] initWithName:@"Confirmation"];
    confirmation.modalPresentationStyle = UIModalPresentationFullScreen;
    [self presentViewController:confirmation animated:NO completion:nil];
}
- (void)close:(id)sender {
    Page *presenter = (Page *)self.presentingViewController;
    [self dismissViewControllerAnimated:YES completion:^ {
        presenter.status.text = @"Dismissed";
    }];
}
@end

@interface NavigationDelegate : UIResponder <UIApplicationDelegate>
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic) NSInteger phase;
@end

@implementation NavigationDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    events = [[NSMutableArray alloc] init];
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    self.window.rootViewController = [[UINavigationController alloc] initWithRootViewController:[[Page alloc] initWithName:@"Home"]];
    [self.window makeKeyAndVisible];
    return YES;
}
- (void)applicationWillResignActive:(UIApplication *)app {
    self.phase = app.applicationState == UIApplicationStateInactive ? 1 : -1;
}
- (void)applicationDidEnterBackground:(UIApplication *)app {
    self.phase = self.phase == 1 && app.applicationState == UIApplicationStateBackground ? 2 : -1;
}
- (void)applicationWillEnterForeground:(UIApplication *)app {
    self.phase = self.phase == 2 && app.applicationState == UIApplicationStateInactive ? 3 : -1;
}
- (void)applicationDidBecomeActive:(UIApplication *)app {
    if (self.phase != 0) {
        visiblePage(self.window.rootViewController).status.text =
            self.phase == 3 && app.applicationState == UIApplicationStateActive ? @"Resumed" : @"Bad resume";
        self.phase = 0;
    }
}
@end

int main(int argc, char **argv) {
    return UIApplicationMain(argc, argv, nil, NSStringFromClass(NavigationDelegate.class));
}
