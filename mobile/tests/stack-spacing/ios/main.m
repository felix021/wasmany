#import <UIKit/UIKit.h>

@interface SpacingCaption : UIView
@property(nonatomic, strong) UILabel *first;
@property(nonatomic, strong) UILabel *last;
@end

@implementation SpacingCaption
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.first = [self label:@"Caption title" y:6 fontSize:10];
        self.last = [self label:@"Caption end" y:34 fontSize:12];
    }
    return self;
}
- (UILabel *)label:(NSString *)text y:(CGFloat)y fontSize:(CGFloat)size {
    UILabel *label = [[UILabel alloc] initWithFrame:CGRectMake(4, y, 76, 20)];
    label.font = [UIFont systemFontOfSize:size];
    label.text = text;
    [self addSubview:label];
    return label;
}
- (UIView *)viewForFirstBaselineLayout { return self.first; }
- (UIView *)viewForLastBaselineLayout { return self.last; }
@end

@interface StackSpacingDemo : NSObject
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic, strong) UIStackView *column;
@property(nonatomic, strong) UILabel *headline;
@property(nonatomic, strong) SpacingCaption *caption;
@property(nonatomic, strong) UILabel *body;
@property(nonatomic, strong) UILabel *status;
@property(nonatomic, strong) UILabel *mode;
@end

@implementation StackSpacingDemo
- (void)addButton:(NSString *)text y:(CGFloat)y action:(SEL)action {
    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    button.frame = CGRectMake(18, y, 230, 30);
    [button setTitle:text forState:UIControlStateNormal];
    [button setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [button addTarget:self action:action forControlEvents:UIControlEventTouchUpInside];
    [self.window addSubview:button];
}
- (UILabel *)statusAt:(CGFloat)y {
    UILabel *label = [[UILabel alloc] initWithFrame:CGRectMake(18, y, 358, 30)];
    label.font = [UIFont systemFontOfSize:13];
    [self.window addSubview:label];
    return label;
}
- (void)start {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    self.status = [self statusAt:18];
    self.mode = [self statusAt:45];
    self.headline = [UILabel new];
    self.headline.font = [UIFont systemFontOfSize:20];
    self.headline.text = @"Headline";
    self.caption = [[SpacingCaption alloc] initWithFrame:CGRectMake(0, 0, 100, 60)];
    self.body = [UILabel new];
    self.body.font = [UIFont systemFontOfSize:16];
    self.body.numberOfLines = 0;
    self.body.text = @"First line\nNext";
    self.column = [[UIStackView alloc] initWithArrangedSubviews:@[self.headline, self.caption, self.body, [UIView new]]];
    self.column.frame = CGRectMake(18, 84, 270, 310);
    self.column.axis = UILayoutConstraintAxisVertical;
    self.column.baselineRelativeArrangement = YES;
    self.column.spacing = 34;
    [self.column setCustomSpacing:38 afterView:self.headline];
    [self.column setCustomSpacing:UIStackViewSpacingUseSystem afterView:self.caption];

    [self.window addSubview:self.column];
    [self addButton:@"Toggle baselines" y:406 action:@selector(toggle:)];
    [self addButton:@"Narrow column" y:443 action:@selector(narrow:)];
    [self addButton:@"Hide caption" y:480 action:@selector(hide:)];
    [self addButton:@"Move headline" y:517 action:@selector(move:)];
    [self addButton:@"Reset headline gap" y:554 action:@selector(reset:)];
    [self addButton:@"System column gap" y:591 action:@selector(systemGap:)];
    [self addButton:@"Caption baseline gap" y:628 action:@selector(captionGap:)];
    [self.window makeKeyAndVisible];
    [self report];
}
- (void)report {
    [self.window layoutIfNeeded];
    CGRect headline = self.headline.frame, body = self.body.frame;
    NSString *caption = self.caption.hidden ? @"hidden" : [NSString stringWithFormat:@"%.1f", self.caption.frame.origin.y];
    self.status.text = [NSString stringWithFormat:@"Headline %.1f  Caption %@  Body %.1f %.1f",
        headline.origin.y, caption, body.origin.y, body.size.height];
    CGFloat gap = [self.column customSpacingAfterView:self.headline];
    NSString *gapText = gap == UIStackViewSpacingUseDefault ? @"default" : [NSString stringWithFormat:@"%.0f", gap];
    self.mode.text = [NSString stringWithFormat:@"%@  Headline gap %@", self.column.isBaselineRelativeArrangement ? @"Baselines" : @"Edges", gapText];
}
- (void)toggle:(id)sender {
    self.column.baselineRelativeArrangement = !self.column.isBaselineRelativeArrangement;
    [self report];
}
- (void)narrow:(id)sender {
    CGRect frame = self.column.frame;
    frame.size.width = 86;
    self.column.frame = frame;
    [self report];
}
- (void)captionGap:(id)sender {
    [self.column setCustomSpacing:56 afterView:self.caption];
    [self report];
}
- (void)hide:(id)sender {
    self.caption.hidden = YES;
    [self report];
}
- (void)move:(id)sender {
    self.caption.hidden = NO;
    [self.column insertArrangedSubview:self.headline atIndex:1];
    [self report];
}
- (void)reset:(id)sender {
    [self.column setCustomSpacing:UIStackViewSpacingUseDefault afterView:self.headline];
    [self report];
}
- (void)systemGap:(id)sender {
    self.column.spacing = UIStackViewSpacingUseSystem;
    [self report];
}
@end

static StackSpacingDemo *demo;
int main(void) {
    demo = [StackSpacingDemo new];
    [demo start];
    return 0;
}
