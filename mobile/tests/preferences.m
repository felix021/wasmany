#import <UIKit/UIKit.h>

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    UILabel *label = [[UILabel alloc] initWithFrame:CGRectMake(0, 80, 300, 40)];
    NSUserDefaults *prefs = [NSUserDefaults standardUserDefaults];
    NSInteger count = [prefs integerForKey:@"launch"] + 1;
    [prefs setInteger:count forKey:@"launch"];
    label.text = [NSString stringWithFormat:@"Launch %ld", (long)[prefs integerForKey:@"launch"]];
    [window addSubview:label];
    [window makeKeyAndVisible];
    return 0;
}
