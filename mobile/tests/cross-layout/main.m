#import <UIKit/UIKit.h>

static UIView *container(UIView *parent) {
    UIView *view = [[UIView alloc] init];
    view.translatesAutoresizingMaskIntoConstraints = NO;
    [parent addSubview:view];
    return view;
}

@interface Form : NSObject
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic, strong) UIView *leftInner;
@property(nonatomic, strong) UIView *rightInner;
@property(nonatomic, strong) UITextField *field;
@property(nonatomic, strong) UILabel *status;
@property(nonatomic, strong) NSLayoutConstraint *leftInset;
@property(nonatomic, strong) NSLayoutConstraint *topInset;
@property(nonatomic, strong) NSLayoutConstraint *rightInset;
@property(nonatomic, strong) NSLayoutConstraint *fieldGap;
@end

@implementation Form
- (void)setup {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(20, 24, 260, 36)];
    [self.window addSubview:self.status];

    UIView *left = container(self.window);
    UIView *right = container(self.window);
    left.backgroundColor = [UIColor colorWithWhite:0.9 alpha:1];
    right.backgroundColor = [UIColor colorWithWhite:0.93 alpha:1];
    self.leftInner = container(left);
    self.rightInner = container(right);

    UILabel *name = [[UILabel alloc] init];
    name.text = @"Name";
    name.translatesAutoresizingMaskIntoConstraints = NO;
    [self.leftInner addSubview:name];

    self.field = [[UITextField alloc] init];
    self.field.text = @"Taylor";
    self.field.placeholder = @"First name";
    self.field.borderStyle = UITextBorderStyleRoundedRect;
    self.field.translatesAutoresizingMaskIntoConstraints = NO;
    [self.rightInner addSubview:self.field];

    self.leftInset = [left.leadingAnchor constraintEqualToAnchor:self.window.leadingAnchor constant:20];
    self.topInset = [left.topAnchor constraintEqualToAnchor:self.window.safeAreaLayoutGuide.topAnchor constant:37];
    self.rightInset = [right.leadingAnchor constraintEqualToAnchor:self.window.leadingAnchor constant:150];
    self.fieldGap = [self.field.leadingAnchor constraintEqualToAnchor:name.trailingAnchor constant:72];

    [NSLayoutConstraint activateConstraints:@[
        self.leftInset, self.topInset, self.rightInset, self.fieldGap,
        [left.widthAnchor constraintEqualToConstant:120],
        [left.heightAnchor constraintEqualToConstant:96],
        [right.topAnchor constraintEqualToAnchor:self.window.topAnchor constant:100],
        [right.trailingAnchor constraintEqualToAnchor:self.window.trailingAnchor constant:-20],
        [right.heightAnchor constraintEqualToConstant:96],

        [self.leftInner.leadingAnchor constraintEqualToAnchor:left.leadingAnchor constant:10],
        [self.leftInner.trailingAnchor constraintEqualToAnchor:left.trailingAnchor constant:-10],
        [self.leftInner.topAnchor constraintEqualToAnchor:left.topAnchor constant:12],
        [self.leftInner.heightAnchor constraintEqualToConstant:56],

        [self.rightInner.leadingAnchor constraintEqualToAnchor:right.leadingAnchor constant:12],
        [self.rightInner.trailingAnchor constraintEqualToAnchor:right.trailingAnchor constant:-12],
        [self.rightInner.topAnchor constraintEqualToAnchor:right.topAnchor constant:8],
        [self.rightInner.heightAnchor constraintEqualToConstant:64],

        [name.leadingAnchor constraintEqualToAnchor:self.leftInner.leadingAnchor constant:8],
        [name.topAnchor constraintEqualToAnchor:self.leftInner.topAnchor constant:10],
        [name.widthAnchor constraintEqualToConstant:70],
        [name.heightAnchor constraintEqualToConstant:24],

        [self.field.topAnchor constraintEqualToAnchor:name.topAnchor constant:6],
        [self.field.trailingAnchor constraintEqualToAnchor:self.window.trailingAnchor constant:-40],
        [self.field.heightAnchor constraintEqualToConstant:32],
    ]];

    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(285, 24, 86, 36);
    [button setTitle:@"Reflow" forState:UIControlStateNormal];
    [button setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [button addTarget:self action:@selector(reflow:) forControlEvents:UIControlEventTouchUpInside];
    [self.window addSubview:button];
    [self.window makeKeyAndVisible];
    [self.window layoutIfNeeded];
    [self updateStatus];
}
- (void)reflow:(UIButton *)sender {
    self.leftInset.constant = 48;
    self.topInset.constant = 55;
    self.rightInset.constant = 182;
    self.fieldGap.constant = 64;
    CGRect bounds = self.rightInner.bounds;
    bounds.origin = CGPointMake(6, 4);
    self.rightInner.bounds = bounds;
    [self.window layoutIfNeeded];
    [self updateStatus];
}
- (void)updateStatus {
    CGRect frame = [self.field convertRect:self.field.bounds toView:self.window];
    CGRect rect = [self.leftInner convertRect:self.field.bounds fromView:self.field];
    CGPoint point = [self.field convertPoint:self.field.bounds.origin toView:self.leftInner];
    CGPoint back = [self.field convertPoint:point fromView:self.leftInner];
    if (point.x != rect.origin.x || point.y != rect.origin.y ||
        back.x != self.field.bounds.origin.x || back.y != self.field.bounds.origin.y) {
        self.status.text = @"Coordinate conversion failed";
        return;
    }
    self.status.text = [NSString stringWithFormat:@"Field %ld,%ld width %ld",
        (long)frame.origin.x, (long)frame.origin.y, (long)frame.size.width];
}
@end

static Form *form;
int main(void) {
    form = [[Form alloc] init];
    [form setup];
    return 0;
}
