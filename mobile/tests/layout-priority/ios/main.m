#import <UIKit/UIKit.h>

@interface MeasuredLabel : UILabel
@end

@implementation MeasuredLabel
- (CGSize)intrinsicContentSize {
    return CGSizeMake(self.text.length * 10 + 20, 28);
}
@end

@interface PriorityForm : NSObject
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic, strong) MeasuredLabel *left;
@property(nonatomic, strong) MeasuredLabel *right;
@property(nonatomic, strong) MeasuredLabel *stackLeft;
@property(nonatomic, strong) MeasuredLabel *stackRight;
@property(nonatomic, strong) UIStackView *stack;
@property(nonatomic, strong) UILabel *status;
@property(nonatomic, strong) NSLayoutConstraint *rowWidth;
@property(nonatomic, strong) NSLayoutConstraint *rightWidth;
@end

@implementation PriorityForm
- (MeasuredLabel *)makeLabel:(NSString *)text color:(UIColor *)color {
    MeasuredLabel *label = [MeasuredLabel new];
    label.translatesAutoresizingMaskIntoConstraints = NO;
    label.backgroundColor = color;
    label.text = text;
    return label;
}
- (void)prioritiesWithLeftCompression:(UILayoutPriority)left right:(UILayoutPriority)right {
    for (MeasuredLabel *label in @[self.left, self.stackLeft]) {
        [label setContentHuggingPriority:200 forAxis:UILayoutConstraintAxisHorizontal];
        [label setContentCompressionResistancePriority:left forAxis:UILayoutConstraintAxisHorizontal];
    }
    for (MeasuredLabel *label in @[self.right, self.stackRight]) {
        [label setContentHuggingPriority:700 forAxis:UILayoutConstraintAxisHorizontal];
        [label setContentCompressionResistancePriority:right forAxis:UILayoutConstraintAxisHorizontal];
    }
}
- (void)addButton:(NSString *)text y:(CGFloat)y action:(SEL)action {
    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(20, y, 210, 42);
    [button setTitle:text forState:UIControlStateNormal];
    [button setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [button addTarget:self action:action forControlEvents:UIControlEventTouchUpInside];
    [self.window addSubview:button];
}
- (void)start {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(20, 24, 350, 40)];
    [self.window addSubview:self.status];

    UIView *row = [UIView new];
    row.translatesAutoresizingMaskIntoConstraints = NO;
    [self.window addSubview:row];

    self.left = [self makeLabel:@"Left" color:[UIColor colorWithRed:0.75 green:0.87 blue:1 alpha:1]];
    self.right = [self makeLabel:@"Right" color:[UIColor colorWithRed:0.79 green:0.97 blue:0.83 alpha:1]];
    self.stackLeft = [self makeLabel:@"Left" color:self.left.backgroundColor];
    self.stackRight = [self makeLabel:@"Right" color:self.right.backgroundColor];
    [self prioritiesWithLeftCompression:200 right:900];
    [row addSubview:self.left];
    [row addSubview:self.right];
    self.rowWidth = [row.widthAnchor constraintEqualToConstant:240];
    self.rightWidth = [self.right.widthAnchor constraintEqualToConstant:50];
    self.rightWidth.priority = 120;
    [NSLayoutConstraint activateConstraints:@[
        self.rowWidth, self.rightWidth,
        [row.leadingAnchor constraintEqualToAnchor:self.window.leadingAnchor constant:20],
        [row.topAnchor constraintEqualToAnchor:self.window.topAnchor constant:80],
        [row.heightAnchor constraintEqualToConstant:30],
        [self.left.leadingAnchor constraintEqualToAnchor:row.leadingAnchor],
        [self.left.topAnchor constraintEqualToAnchor:row.topAnchor],
        [self.left.bottomAnchor constraintEqualToAnchor:row.bottomAnchor],
        [self.right.leadingAnchor constraintEqualToAnchor:self.left.trailingAnchor constant:8],
        [self.right.trailingAnchor constraintEqualToAnchor:row.trailingAnchor],
        [self.right.topAnchor constraintEqualToAnchor:row.topAnchor],
        [self.right.bottomAnchor constraintEqualToAnchor:row.bottomAnchor],
    ]];

    self.stack = [[UIStackView alloc] initWithArrangedSubviews:@[self.stackLeft, self.stackRight]];
    self.stack.spacing = 8;
    self.stack.frame = CGRectMake(20, 136, 240, 30);
    [self.window addSubview:self.stack];
    [self addButton:@"Grow content" y:192 action:@selector(grow:)];
    [self addButton:@"Swap priority" y:238 action:@selector(swap:)];
    [self addButton:@"Raise width rule" y:284 action:@selector(raise:)];
    [self.window makeKeyAndVisible];
    [self updateStatus];
}
- (void)updateStatus {
    [self.window layoutIfNeeded];
    self.status.text = [NSString stringWithFormat:@"Row %.0f/%.0f  Stack %.0f/%.0f",
        self.left.frame.size.width, self.right.frame.size.width,
        self.stackLeft.frame.size.width, self.stackRight.frame.size.width];
}
- (void)grow:(id)sender {
    self.left.text = @"Left expands";
    self.stackLeft.text = @"Left expands";
    [self.left invalidateIntrinsicContentSize];
    [self.stackLeft invalidateIntrinsicContentSize];
    self.rowWidth.constant = 188;
    self.stack.frame = CGRectMake(20, 136, 188, 30);
    [self updateStatus];
}
- (void)swap:(id)sender {
    [self prioritiesWithLeftCompression:930 right:200];
    [self updateStatus];
}
- (void)raise:(id)sender {
    self.rightWidth.priority = 970;
    [self updateStatus];
}
@end

static PriorityForm *form;
int main(void) {
    form = [PriorityForm new];
    [form start];
    return 0;
}
