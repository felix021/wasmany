#import <UIKit/UIKit.h>

@interface SDCActionCell : UICollectionViewCell
@property(nonatomic, weak) IBOutlet UIView *highlightedBackgroundView;
@property(nonatomic, weak) IBOutlet UIStackView *stackView;
@property(nonatomic, weak) IBOutlet UILabel *titleLabel;
@property(nonatomic) BOOL outletsReady;
@end

@implementation SDCActionCell
- (void)awakeFromNib {
    [super awakeFromNib];
    self.outletsReady = self.highlightedBackgroundView && self.stackView &&
        [self.titleLabel.text isEqualToString:@"Label"] &&
        [self.stackView.arrangedSubviews containsObject:self.titleLabel];
}
@end

@interface LandingController : UIViewController
@property(nonatomic) NSInteger loads;
@property(nonatomic, strong) UILabel *status;
@end

@implementation LandingController
- (void)viewDidLoad {
    [super viewDidLoad];
    self.loads++;
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(20, 52, 350, 44)];
    SDCActionCell *cell = (SDCActionCell *)self.view;
    BOOL ready = [cell isKindOfClass:SDCActionCell.class] && cell.outletsReady;
    NSProcessInfo *info = NSProcessInfo.processInfo;
    NSOperatingSystemVersion version = info.operatingSystemVersion;
    if (@available(iOS 99.0, *)) ready = NO;
    if (![info isOperatingSystemAtLeastVersion:version] ||
        [info isOperatingSystemAtLeastVersion:(NSOperatingSystemVersion){version.majorVersion, version.minorVersion, version.patchVersion + 1}]) ready = NO;
    self.status.text = ready ? @"Nib controller loaded" : @"Nib root or outlets missing";
    [self.view addSubview:self.status];
    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(20, 110, 225, 44);
    [button setTitle:@"Check nib view" forState:UIControlStateNormal];
    [button addTarget:self action:@selector(checkView:) forControlEvents:UIControlEventTouchUpInside];
    [self.view addSubview:button];
}
- (void)viewDidAppear:(BOOL)animated {
    [super viewDidAppear:animated];
    if ([self.status.text isEqualToString:@"Nib controller loaded"]) {
        self.status.text = @"Nib controller appeared";
    }
}
- (void)checkView:(id)sender {
    UIView *first = self.viewIfLoaded;
    [self loadViewIfNeeded];
    self.status.text = self.loads == 1 && first == self.view
        ? @"Nib view kept" : @"Nib loaded again";
}
@end

@interface LaunchDelegate : UIResponder <UIApplicationDelegate>
@property(nonatomic, strong) UIWindow *window;
@end

@implementation LaunchDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    NSString *path = [NSBundle.mainBundle pathForResource:@"Screens" ofType:@"bundle"];
    NSBundle *bundle = [NSBundle bundleWithPath:path];
    LandingController *landing = [[LandingController alloc] initWithNibName:@"Landing" bundle:bundle];
    if (landing.isViewLoaded || landing.viewIfLoaded || landing.nibBundle != bundle ||
        ![landing.nibName isEqualToString:@"Landing"]) {
        return NO;
    }
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    self.window.rootViewController = landing;
    [self.window makeKeyAndVisible];
    return YES;
}
@end

int main(int argc, char **argv) {
    return UIApplicationMain(argc, argv, nil, NSStringFromClass(LaunchDelegate.class));
}
