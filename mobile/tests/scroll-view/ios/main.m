#import <UIKit/UIKit.h>

@interface ScrollScreen : UIViewController <UIScrollViewDelegate>
@property(nonatomic, strong) UIScrollView *scroll;
@property(nonatomic, strong) UILabel *status;
@property(nonatomic, strong) UILabel *insetStatus;
@end

@implementation ScrollScreen
- (void)viewDidLoad {
    [super viewDidLoad];
    self.view.backgroundColor = UIColor.whiteColor;
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(20, 55, 300, 30)];
    [self.view addSubview:self.status];
    self.insetStatus = [[UILabel alloc] initWithFrame:CGRectMake(125, 95, 230, 32)];
    [self.view addSubview:self.insetStatus];
    UIButton *jump = [UIButton buttonWithType:UIButtonTypeSystem];
    jump.frame = CGRectMake(20, 95, 100, 32);
    [jump setTitle:@"Jump" forState:UIControlStateNormal];
    [jump addTarget:self action:@selector(jump) forControlEvents:UIControlEventTouchUpInside];
    [self.view addSubview:jump];
    UIButton *overshoot = [UIButton buttonWithType:UIButtonTypeSystem];
    overshoot.frame = CGRectMake(20, 320, 100, 32);
    [overshoot setTitle:@"Overshoot" forState:UIControlStateNormal];
    [overshoot addTarget:self action:@selector(overshoot) forControlEvents:UIControlEventTouchUpInside];
    [self.view addSubview:overshoot];

    self.scroll = [[UIScrollView alloc] initWithFrame:CGRectMake(20, 150, 220, 160)];
    self.scroll.contentSize = CGSizeMake(640, 800);
    self.scroll.backgroundColor = UIColor.lightGrayColor;
    self.scroll.delegate = self;
    [self.view addSubview:self.scroll];

    UILabel *target = [[UILabel alloc] initWithFrame:CGRectMake(390, 530, 80, 30)];
    target.text = @"Target";
    [self.scroll addSubview:target];
    self.scroll.contentInsetAdjustmentBehavior = UIScrollViewContentInsetAdjustmentNever;
    self.scroll.contentInset = UIEdgeInsetsMake(11, 17, 23, 29);
}

- (void)jump {
    [self.scroll scrollRectToVisible:CGRectMake(390, 530, 80, 30) animated:NO];
}

- (void)overshoot {
    self.scroll.contentOffset = CGPointMake(-27, -21);
}

- (void)scrollViewDidChangeAdjustedContentInset:(UIScrollView *)scrollView {
    UIEdgeInsets given = scrollView.contentInset;
    UIEdgeInsets adjusted = scrollView.adjustedContentInset;
    if (scrollView.contentInsetAdjustmentBehavior == UIScrollViewContentInsetAdjustmentNever &&
            given.top == 11 && given.left == 17 && given.bottom == 23 && given.right == 29 &&
            UIEdgeInsetsEqualToEdgeInsets(given, adjusted)) {
        self.insetStatus.text = @"Insets 11,17,23,29";
    }
}

- (void)scrollViewDidScroll:(UIScrollView *)scrollView {
    CGPoint offset = scrollView.contentOffset;
    CGRect bounds = scrollView.bounds;
    if (!CGPointEqualToPoint(offset, bounds.origin) ||
            bounds.size.width != 220 || bounds.size.height != 160) {
        self.status.text = @"Unexpected bounds";
        return;
    }
    self.status.text = [NSString stringWithFormat:@"Offset %d,%d", (int)offset.x, (int)offset.y];
}
@end

@interface AppDelegate : UIResponder <UIApplicationDelegate>
@property(nonatomic, strong) UIWindow *window;
@end

@implementation AppDelegate
- (BOOL)application:(UIApplication *)application didFinishLaunchingWithOptions:(NSDictionary *)options {
    self.window = [[UIWindow alloc] initWithFrame:UIScreen.mainScreen.bounds];
    self.window.rootViewController = [ScrollScreen new];
    [self.window makeKeyAndVisible];
    return YES;
}
@end

int main(int argc, char **argv) {
    @autoreleasepool {
        return UIApplicationMain(argc, argv, nil, NSStringFromClass(AppDelegate.class));
    }
}
