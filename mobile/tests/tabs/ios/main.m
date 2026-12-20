#import <UIKit/UIKit.h>

@interface TabPage : UIViewController
@property(nonatomic, strong) UILabel *status;
@property(nonatomic, strong) UITextField *draft;
- (instancetype)initWithTitle:(NSString *)title;
@end

@implementation TabPage
- (instancetype)initWithTitle:(NSString *)title {
    self = [super initWithNibName:nil bundle:nil];
    if (self) self.title = title;
    return self;
}

- (void)addButton:(NSString *)title action:(SEL)action y:(CGFloat)y {
    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(24, y, 260, 44);
    [button setTitle:title forState:UIControlStateNormal];
    [button setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [button addTarget:self action:action forControlEvents:UIControlEventTouchUpInside];
    [self.view addSubview:button];
}

- (void)viewDidLoad {
    [super viewDidLoad];
    self.view.backgroundColor = UIColor.whiteColor;
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(24, 74, 330, 40)];
    [self.view addSubview:self.status];
    if ([self.title isEqualToString:@"Tasks"]) {
        self.status.text = @"Tasks root";
        [self addButton:@"Open task" action:@selector(open:) y:135];
    } else if ([self.title isEqualToString:@"Notes"]) {
        self.status.text = @"Notes root";
        [self addButton:@"Open note" action:@selector(open:) y:135];
    } else if ([self.title isEqualToString:@"Task detail"] || [self.title isEqualToString:@"Note detail"]) {
        BOOL task = [self.title isEqualToString:@"Task detail"];
        self.status.text = self.tabBarController ? @"Editor ready" : @"Missing tab parent";
        self.draft = [[UITextField alloc] initWithFrame:CGRectMake(24, 135, 320, 44)];
        self.draft.borderStyle = UITextBorderStyleRoundedRect;
        self.draft.placeholder = task ? @"Task draft" : @"Note draft";
        self.draft.text = task ? @"Initial task" : @"Initial note";
        [self.view addSubview:self.draft];
        if (task) [self addButton:@"Hide tabs" action:@selector(hideTabs:) y:200];
        else [self addButton:@"Present" action:@selector(presentModal:) y:200];
    } else if ([self.title isEqualToString:@"Modal"]) {
        self.status.text = @"Modal ready";
        [self addButton:@"Close modal" action:@selector(closeModal:) y:135];
    } else {
        self.status.text = self.title;
    }
}

- (void)open:(id)sender {
    NSString *title = [self.title isEqualToString:@"Tasks"] ? @"Task detail" : @"Note detail";
    [self.navigationController pushViewController:[[TabPage alloc] initWithTitle:title] animated:YES];
}

- (void)hideTabs:(id)sender {
    TabPage *page = [[TabPage alloc] initWithTitle:@"Full height"];
    page.hidesBottomBarWhenPushed = YES;
    [self.navigationController pushViewController:page animated:YES];
}

- (void)presentModal:(id)sender {
    TabPage *modal = [[TabPage alloc] initWithTitle:@"Modal"];
    modal.modalPresentationStyle = UIModalPresentationFullScreen;
    [self presentViewController:modal animated:YES completion:nil];
}

- (void)closeModal:(id)sender {
    [self dismissViewControllerAnimated:YES completion:nil];
}
@end

@interface TabsDelegate : UIResponder <UIApplicationDelegate, UITabBarControllerDelegate>
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic) NSInteger phase;
@end

static TabPage *activePage(UITabBarController *tabs) {
    UIViewController *selected = tabs.selectedViewController;
    if ([selected isKindOfClass:UINavigationController.class]) {
        selected = ((UINavigationController *)selected).topViewController;
    }
    while (selected.presentedViewController) selected = selected.presentedViewController;
    return (TabPage *)selected;
}

@implementation TabsDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    UITabBarController *tabs = [[UITabBarController alloc] init];
    UINavigationController *tasks = [[UINavigationController alloc]
        initWithRootViewController:[[TabPage alloc] initWithTitle:@"Tasks"]];
    UINavigationController *notes = [[UINavigationController alloc]
        initWithRootViewController:[[TabPage alloc] initWithTitle:@"Notes"]];
    TabPage *locked = [[TabPage alloc] initWithTitle:@"Locked"];
    TabPage *disabled = [[TabPage alloc] initWithTitle:@"Disabled"];
    tasks.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"Tasks" image:nil tag:1];
    notes.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"Notes" image:nil selectedImage:nil];
    notes.tabBarItem.badgeValue = @"2";
    locked.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"Locked" image:nil tag:3];
    disabled.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"Disabled" image:nil tag:4];
    disabled.tabBarItem.enabled = NO;
    tabs.delegate = self;
    [tabs setViewControllers:@[tasks, notes, locked, disabled] animated:NO];
    tabs.selectedIndex = 0;
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    self.window.rootViewController = tabs;
    [self.window makeKeyAndVisible];
    return YES;
}

- (BOOL)tabBarController:(UITabBarController *)tabs shouldSelectViewController:(UIViewController *)controller {
    if (controller.tabBarItem.tag == 3) {
        activePage(tabs).status.text = @"Vetoed Locked";
        return NO;
    }
    return YES;
}

- (void)tabBarController:(UITabBarController *)tabs didSelectViewController:(UIViewController *)controller {
    if (tabs.selectedViewController == controller && controller.tabBarController == tabs) {
        activePage(tabs).status.text = [NSString stringWithFormat:@"Selected %@", controller.tabBarItem.title];
    } else {
        activePage(tabs).status.text = @"Bad selection";
    }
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
        activePage((UITabBarController *)self.window.rootViewController).status.text =
            self.phase == 3 && app.applicationState == UIApplicationStateActive ? @"Resumed" : @"Bad resume";
        self.phase = 0;
    }
}
@end

int main(int argc, char **argv) {
    return UIApplicationMain(argc, argv, nil, NSStringFromClass(TabsDelegate.class));
}
