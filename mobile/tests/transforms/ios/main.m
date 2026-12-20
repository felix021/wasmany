#import <UIKit/UIKit.h>
#include <math.h>

static UILabel *status;

static NSInteger pixel(CGFloat value) {
    return (NSInteger)(value >= 0 ? value + 0.5 : value - 0.5);
}

@interface ProbeView : UIView
@end

@implementation ProbeView
- (void)touchesMoved:(NSSet<UITouch *> *)touches withEvent:(UIEvent *)event {
    UITouch *touch = touches.anyObject;
    CGPoint p = [touch locationInView:self];
    CGPoint prev = [touch previousLocationInView:self];
    status.text = [NSString stringWithFormat:@"Move %ld,%ld from %ld,%ld",
        (long)pixel(p.x), (long)pixel(p.y), (long)pixel(prev.x), (long)pixel(prev.y)];
}
- (void)touchesEnded:(NSSet<UITouch *> *)touches withEvent:(UIEvent *)event {
    UITouch *touch = touches.anyObject;
    CGPoint p = [touch locationInView:self];
    CGPoint world = [touch locationInView:nil];
    CGPoint expected = [self convertPoint:p toView:nil];
    if (touch.view != self || fabs(world.x - expected.x) > .01 || fabs(world.y - expected.y) > .01) {
        status.text = @"Touch conversion failed";
        return;
    }
    status.text = [NSString stringWithFormat:@"Touch %ld,%ld", (long)pixel(p.x), (long)pixel(p.y)];
}
@end

@interface Scene : NSObject
@property(nonatomic, strong) UIWindow *window;
@property(nonatomic, strong) UIView *outer;
@property(nonatomic, strong) UIView *inner;
@property(nonatomic, strong) ProbeView *probe;
@property(nonatomic, strong) NSLayoutConstraint *referenceLeading;
@end

@implementation Scene
- (void)showTarget {
    CGRect rect = [self.probe convertRect:self.probe.bounds toView:self.window];
    CGPoint anchor = [self.probe convertPoint:self.probe.bounds.origin toView:nil];
    CGPoint back = [self.probe convertPoint:anchor fromView:nil];
    CGRect parentFrame = self.outer.frame;
    if (pixel(rect.origin.x) != pixel(anchor.x) || pixel(rect.origin.y) != pixel(anchor.y) ||
        pixel(back.x) != 0 || pixel(back.y) != 0 ||
        pixel(rect.size.width) != 80 || pixel(rect.size.height) != 48 ||
        pixel(parentFrame.origin.x) != 90 || pixel(parentFrame.origin.y) != 90 ||
        pixel(parentFrame.size.width) != 180 || pixel(parentFrame.size.height) != 240) {
        status.text = @"Geometry mismatch";
        return;
    }
    status.text = [NSString stringWithFormat:@"Target %ld,%ld",
        (long)pixel(rect.origin.x), (long)pixel(rect.origin.y)];
}
- (void)moveProbe:(UIButton *)sender {
    self.referenceLeading.constant = 38;
    [self.window layoutIfNeeded];
    [self showTarget];
}
- (void)setup {
    self.window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(20, 24, 240, 44)];
    [self.window addSubview:status];

    UIButton *move = [UIButton buttonWithType:UIButtonTypeSystem];
    move.frame = CGRectMake(274, 24, 96, 44);
    [move setTitle:@"Move" forState:UIControlStateNormal];
    [move setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [move addTarget:self action:@selector(moveProbe:) forControlEvents:UIControlEventTouchUpInside];
    [self.window addSubview:move];

    self.outer = [[UIView alloc] init];
    self.inner = [[UIView alloc] init];
    self.probe = [[ProbeView alloc] init];
    UIView *reference = [[UIView alloc] init];
    self.outer.backgroundColor = [UIColor colorWithWhite:0.88 alpha:1];
    self.inner.backgroundColor = [UIColor colorWithWhite:0.97 alpha:1];
    reference.backgroundColor = UIColor.orangeColor;
    self.probe.backgroundColor = UIColor.blueColor;
    self.outer.translatesAutoresizingMaskIntoConstraints = NO;
    self.inner.translatesAutoresizingMaskIntoConstraints = NO;
    self.probe.translatesAutoresizingMaskIntoConstraints = NO;
    reference.translatesAutoresizingMaskIntoConstraints = NO;
    [self.window addSubview:self.outer];
    [self.outer addSubview:self.inner];
    [self.outer addSubview:reference];
    [self.inner addSubview:self.probe];
    UILabel *tag = [[UILabel alloc] initWithFrame:CGRectMake(0, 0, 80, 48)];
    tag.textAlignment = NSTextAlignmentCenter;
    tag.textColor = UIColor.whiteColor;
    tag.text = @"Probe";
    [self.probe addSubview:tag];

    self.referenceLeading = [reference.leadingAnchor constraintEqualToAnchor:self.outer.leadingAnchor constant:18];
    [NSLayoutConstraint activateConstraints:@[
        [self.outer.leadingAnchor constraintEqualToAnchor:self.window.leadingAnchor constant:60],
        [self.outer.topAnchor constraintEqualToAnchor:self.window.topAnchor constant:120],
        [self.outer.widthAnchor constraintEqualToConstant:240],
        [self.outer.heightAnchor constraintEqualToConstant:180],
        [self.inner.leadingAnchor constraintEqualToAnchor:self.outer.leadingAnchor constant:44],
        [self.inner.topAnchor constraintEqualToAnchor:self.outer.topAnchor constant:24],
        [self.inner.widthAnchor constraintEqualToConstant:140],
        [self.inner.heightAnchor constraintEqualToConstant:96],
        self.referenceLeading,
        [reference.topAnchor constraintEqualToAnchor:self.outer.topAnchor constant:8],
        [reference.widthAnchor constraintEqualToConstant:40],
        [reference.heightAnchor constraintEqualToConstant:12],
        [self.probe.leadingAnchor constraintEqualToAnchor:reference.trailingAnchor],
        [self.probe.topAnchor constraintEqualToAnchor:self.inner.topAnchor constant:16],
        [self.probe.widthAnchor constraintEqualToConstant:80],
        [self.probe.heightAnchor constraintEqualToConstant:48],
    ]];

    self.outer.transform = CGAffineTransformMakeRotation(M_PI_2);
    self.inner.transform = CGAffineTransformInvert(self.outer.transform);
    [self.window makeKeyAndVisible];
    [self.window layoutIfNeeded];
    [self showTarget];
}
@end

static Scene *scene;

int main(void) {
    scene = [[Scene alloc] init];
    [scene setup];
    return 0;
}
