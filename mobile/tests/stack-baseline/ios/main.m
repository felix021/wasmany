#import <UIKit/UIKit.h>

@interface BaselineAccessory : UIView
@property(nonatomic, strong) UILabel *headline;
@property(nonatomic, strong) UILabel *caption;
@end

@implementation BaselineAccessory
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.headline = [self addText:@"Accessory" y:5];
        self.caption = [self addText:@"Caption" y:31];
    }
    return self;
}
- (UILabel *)addText:(NSString *)text y:(CGFloat)y {
    UILabel *label = [UILabel new];
    label.text = text;
    label.font = [UIFont systemFontOfSize:10];
    label.translatesAutoresizingMaskIntoConstraints = NO;
    [self addSubview:label];
    [NSLayoutConstraint activateConstraints:@[
        [label.leadingAnchor constraintEqualToAnchor:self.leadingAnchor constant:4],
        [label.topAnchor constraintEqualToAnchor:self.topAnchor constant:y],
        [label.widthAnchor constraintEqualToConstant:70],
        [label.heightAnchor constraintEqualToConstant:20],
    ]];
    return label;
}
- (UIView *)viewForFirstBaselineLayout { return self.headline; }
- (UIView *)viewForLastBaselineLayout { return self.caption; }
@end

@interface StackBaselineDemo : NSObject
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic, strong) UIStackView *stack;
@property(nonatomic, strong) UILabel *title;
@property(nonatomic, strong) UILabel *status;
@property(nonatomic, strong) BaselineAccessory *accessory;
@end

@implementation StackBaselineDemo
- (void)addAction:(NSString *)text y:(CGFloat)y selector:(SEL)selector {
    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(20, y, 220, 32);
    [button setTitle:text forState:UIControlStateNormal];
    [button setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [button addTarget:self action:selector forControlEvents:UIControlEventTouchUpInside];
    [self.window addSubview:button];
}
- (void)start {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    self.status = [[UILabel alloc] initWithFrame:CGRectMake(20, 28, 360, 32)];
    [self.window addSubview:self.status];

    self.title = [UILabel new];
    self.title.text = @"Title";
    self.title.font = [UIFont systemFontOfSize:16];
    self.title.numberOfLines = 0;
    self.accessory = [[BaselineAccessory alloc] initWithFrame:CGRectMake(0, 0, 110, 54)];
    self.stack = [[UIStackView alloc] initWithArrangedSubviews:@[self.title, self.accessory]];
    self.stack.frame = CGRectMake(18, 90, 300, 110);
    self.stack.axis = UILayoutConstraintAxisHorizontal;
    self.stack.alignment = UIStackViewAlignmentFirstBaseline;
    self.stack.distribution = UIStackViewDistributionFillEqually;
    self.stack.spacing = 12;
    [self.window addSubview:self.stack];

    [self addAction:@"Last baseline" y:218 selector:@selector(selectLast:)];
    [self addAction:@"Wrap title" y:256 selector:@selector(wrap:)];
    [self addAction:@"Grow title" y:294 selector:@selector(grow:)];
    [self addAction:@"Narrow row" y:332 selector:@selector(narrow:)];
    [self addAction:@"Hide accessory" y:370 selector:@selector(hide:)];
    [self addAction:@"Reorder accessory" y:408 selector:@selector(reorder:)];
    [self.window makeKeyAndVisible];
    [self report];
}
- (void)report {
    [self.window layoutIfNeeded];
    CGRect title = self.title.frame;
    if (self.accessory.hidden) {
        self.status.text = [NSString stringWithFormat:@"Title %.1f %.1f  Hidden", title.origin.y, title.size.height];
        return;
    }
    self.status.text = [NSString stringWithFormat:@"Title %.1f %.1f  Accessory %.1f %.1f",
        title.origin.y, title.size.height, self.accessory.frame.origin.x, self.accessory.frame.origin.y];
}
- (void)selectLast:(id)sender {
    self.stack.alignment = UIStackViewAlignmentLastBaseline;
    [self report];
}
- (void)wrap:(id)sender {
    self.title.text = @"First line\nNext";
    [self report];
}
- (void)grow:(id)sender {
    self.title.font = [UIFont systemFontOfSize:24];
    [self report];
}
- (void)narrow:(id)sender {
    CGRect frame = self.stack.frame;
    frame.size.width = 172;
    self.stack.frame = frame;
    [self report];
}
- (void)hide:(id)sender {
    self.accessory.hidden = YES;
    [self report];
}
- (void)reorder:(id)sender {
    self.accessory.hidden = NO;
    [self.stack removeArrangedSubview:self.accessory];
    [self.stack insertArrangedSubview:self.accessory atIndex:0];
    [self report];
}
@end

static StackBaselineDemo *demo;
int main(void) {
    demo = [StackBaselineDemo new];
    [demo start];
    return 0;
}
