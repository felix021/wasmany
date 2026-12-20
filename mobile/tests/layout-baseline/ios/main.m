#import <UIKit/UIKit.h>

@interface BaselineForm : NSObject
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic, strong) UILabel *prompt;
@property(nonatomic, strong) UITextField *field;
@property(nonatomic, strong) UIButton *action;
@property(nonatomic, strong) UILabel *details;
@property(nonatomic, strong) UIView *firstMark;
@property(nonatomic, strong) UIView *lastMark;
@property(nonatomic, strong) UILabel *rowStatus;
@property(nonatomic, strong) UILabel *detailStatus;
@property(nonatomic, strong) NSLayoutConstraint *promptHeight;
@property(nonatomic, strong) NSLayoutConstraint *detailsWidth;
@end

@implementation BaselineForm
- (void)addLayoutView:(UIView *)view {
    view.translatesAutoresizingMaskIntoConstraints = NO;
    [self.window addSubview:view];
}
- (UILabel *)addStatusAt:(CGFloat)y {
    UILabel *label = [[UILabel alloc] initWithFrame:CGRectMake(20, y, 350, 30)];
    [self.window addSubview:label];
    return label;
}
- (void)addButton:(NSString *)text y:(CGFloat)y action:(SEL)action {
    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(20, y, 205, 38);
    [button setTitle:text forState:UIControlStateNormal];
    [button setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [button addTarget:self action:action forControlEvents:UIControlEventTouchUpInside];
    [self.window addSubview:button];
}
- (void)start {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    self.rowStatus = [self addStatusAt:18];
    self.detailStatus = [self addStatusAt:44];

    self.prompt = [UILabel new];
    self.prompt.font = [UIFont systemFontOfSize:20];
    self.prompt.text = @"Name";
    [self addLayoutView:self.prompt];
    self.field = [UITextField new];
    self.field.font = [UIFont systemFontOfSize:10];
    self.field.text = @"Taylor";
    self.field.borderStyle = UITextBorderStyleRoundedRect;
    [self addLayoutView:self.field];
    self.action = [UIButton buttonWithType:UIButtonTypeSystem];
    self.action.titleLabel.font = [UIFont systemFontOfSize:30];
    [self.action setTitle:@"Done" forState:UIControlStateNormal];
    [self addLayoutView:self.action];
    self.details = [UILabel new];
    self.details.font = [UIFont systemFontOfSize:16];
    self.details.numberOfLines = 0;
    self.details.text = @"Plan";
    [self addLayoutView:self.details];

    self.firstMark = [UIView new];
    self.firstMark.tag = 101;
    self.firstMark.backgroundColor = UIColor.blueColor;
    self.lastMark = [UIView new];
    self.lastMark.tag = 102;
    self.lastMark.backgroundColor = UIColor.redColor;
    [self addLayoutView:self.firstMark];
    [self addLayoutView:self.lastMark];

    self.promptHeight = [self.prompt.heightAnchor constraintEqualToConstant:25];
    self.detailsWidth = [self.details.widthAnchor constraintEqualToConstant:150];
    [NSLayoutConstraint activateConstraints:@[
        self.promptHeight, self.detailsWidth,
        [self.prompt.leadingAnchor constraintEqualToAnchor:self.window.leadingAnchor constant:20],
        [self.prompt.topAnchor constraintEqualToAnchor:self.window.topAnchor constant:80],
        [self.prompt.widthAnchor constraintEqualToConstant:75],
        [self.field.leadingAnchor constraintEqualToAnchor:self.prompt.trailingAnchor constant:8],
        [self.field.widthAnchor constraintEqualToConstant:96],
        [self.field.heightAnchor constraintEqualToConstant:36],
        [NSLayoutConstraint constraintWithItem:self.field attribute:NSLayoutAttributeBaseline
            relatedBy:NSLayoutRelationEqual toItem:self.prompt attribute:NSLayoutAttributeFirstBaseline
            multiplier:1 constant:0],
        [self.action.leadingAnchor constraintEqualToAnchor:self.field.trailingAnchor constant:8],
        [self.action.firstBaselineAnchor constraintEqualToAnchor:self.prompt.lastBaselineAnchor],
        [self.action.widthAnchor constraintEqualToConstant:92],
        [self.action.heightAnchor constraintEqualToConstant:40],
        [self.details.leadingAnchor constraintEqualToAnchor:self.window.leadingAnchor constant:20],
        [self.details.topAnchor constraintEqualToAnchor:self.window.topAnchor constant:150],
        [self.details.heightAnchor constraintEqualToConstant:100],
        [self.firstMark.leadingAnchor constraintEqualToAnchor:self.window.leadingAnchor constant:188],
        [self.firstMark.topAnchor constraintEqualToAnchor:self.details.firstBaselineAnchor],
        [self.firstMark.widthAnchor constraintEqualToConstant:20],
        [self.firstMark.heightAnchor constraintEqualToConstant:2],
        [self.lastMark.leadingAnchor constraintEqualToAnchor:self.window.leadingAnchor constant:222],
        [self.lastMark.topAnchor constraintEqualToAnchor:self.details.lastBaselineAnchor],
        [self.lastMark.widthAnchor constraintEqualToConstant:20],
        [self.lastMark.heightAnchor constraintEqualToConstant:2],
    ]];
    [self addButton:@"Change text" y:266 action:@selector(change:)];
    [self addButton:@"Resize text" y:310 action:@selector(resize:)];
    [self addButton:@"Narrow label" y:354 action:@selector(narrow:)];
    [self.window makeKeyAndVisible];
    [self updateStatus];
}
- (void)change:(id)sender {
    self.details.text = @"First line\nNext";
    [self updateStatus];
}
- (void)resize:(id)sender {
    self.prompt.font = [UIFont systemFontOfSize:30];
    self.promptHeight.constant = 38;
    self.details.font = [UIFont systemFontOfSize:24];
    [self updateStatus];
}
- (void)narrow:(id)sender {
    self.detailsWidth.constant = 85;
    [self updateStatus];
}
- (void)updateStatus {
    [self.window layoutIfNeeded];
    self.rowStatus.text = [NSString stringWithFormat:@"Field %.1f  Button %.1f",
        self.field.frame.origin.y, self.action.frame.origin.y];
    self.detailStatus.text = [NSString stringWithFormat:@"First %.1f  Last %.1f",
        self.firstMark.frame.origin.y, self.lastMark.frame.origin.y];
}
@end

static BaselineForm *form;
int main(void) {
    form = [BaselineForm new];
    [form start];
    return 0;
}
