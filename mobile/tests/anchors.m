#import <UIKit/UIKit.h>

// ARM64 guest for testing anchor dispatch and CGFloat arguments.
int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    UILabel *label = [[UILabel alloc] init];
    label.text = @"Anchor test";
    label.translatesAutoresizingMaskIntoConstraints = NO;
    [window addSubview:label];
    NSLayoutConstraint *top = [label.topAnchor constraintEqualToAnchor:window.safeAreaLayoutGuide.topAnchor constant:10];
    [NSLayoutConstraint activateConstraints:@[
        top,
        [label.centerXAnchor constraintEqualToAnchor:window.centerXAnchor],
        [label.widthAnchor constraintEqualToAnchor:window.widthAnchor multiplier:0.5 constant:-5],
        [label.heightAnchor constraintEqualToConstant:44]
    ]];
    [window layoutIfNeeded];
    top.constant = 20;
    [window makeKeyAndVisible];
    return 0;
}
