#import <UIKit/UIKit.h>

@interface Dialogs : UIResponder <UIApplicationDelegate>
@property(nonatomic,strong) UIWindow *window;
@property(nonatomic,strong) UILabel *status;
@end

@implementation Dialogs
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)options {
    self.window = [[UIWindow alloc] initWithFrame:UIScreen.mainScreen.bounds];
    UIViewController *vc = [UIViewController new];
    self.window.rootViewController = vc;
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(15, 50, 240, 42)];
    self.status.text = @"Ready";
    [vc.view addSubview:self.status];
    UIButton *open = [UIButton buttonWithType:UIButtonTypeSystem];
    open.frame = CGRectMake(15, 100, 240, 42);
    [open setTitle:@"Edit profile" forState:UIControlStateNormal];
    [open addTarget:self action:@selector(open) forControlEvents:UIControlEventTouchUpInside];
    [vc.view addSubview:open];
    [self.window makeKeyAndVisible];
    return YES;
}

- (void)open { [self edit:1]; }
- (void)edit:(NSInteger)step {
    UIAlertController *dialog = [UIAlertController alertControllerWithTitle:@"Profile" message:nil
                                                            preferredStyle:UIAlertControllerStyleAlert];
    [dialog addTextFieldWithConfigurationHandler:^(UITextField *name) {
        name.placeholder = @"Name";
        name.text = @"Initial";
    }];
    [dialog addTextFieldWithConfigurationHandler:^(UITextField *pin) {
        pin.placeholder = @"Code";
        pin.secureTextEntry = YES;
    }];
    NSArray<UITextField *> *fields = dialog.textFields;
    [dialog addAction:[UIAlertAction actionWithTitle:@"Save" style:UIAlertActionStyleDefault handler:^(UIAlertAction *action) {
        BOOL ok = [fields[0].text isEqualToString:(step == 1 ? @"草稿" : @"")] &&
                  [fields[1].text isEqualToString:(step == 1 ? @"1234" : @"")];
        if (!ok) self.status.text = @"Wrong input";
        else if (step == 1) [self edit:2];
        else self.status.text = @"Saved twice";
    }]];
    [dialog addAction:[UIAlertAction actionWithTitle:@"Cancel" style:UIAlertActionStyleCancel handler:^(UIAlertAction *action) {
        self.status.text = @"Cancelled";
    }]];
    UIAlertAction *disabled = [UIAlertAction actionWithTitle:@"Remove" style:UIAlertActionStyleDestructive handler:^(UIAlertAction *action) {
        self.status.text = @"Unexpected action";
    }];
    disabled.enabled = NO;
    [dialog addAction:disabled];
    [self.window.rootViewController presentViewController:dialog animated:NO completion:nil];
}
@end

int main(int argc, char **argv) {
    return UIApplicationMain(argc, argv, nil, NSStringFromClass(Dialogs.class));
}
