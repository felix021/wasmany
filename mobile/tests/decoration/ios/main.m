#import <UIKit/UIKit.h>

static NSString *const backgroundKind = @"SectionBand";
static NSString *const headerKind = @"SectionHeading";
static const NSInteger sectionCount = 12;
static const CGFloat pitch = 38;
static NSInteger bandsCreated, bandsReused, cellsEnded, headersEnded, failures;

@interface Band : UICollectionReusableView
@property(nonatomic, strong) UILabel *caption;
@end

@implementation Band
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        bandsCreated++;
        _caption = [[UILabel alloc] initWithFrame:CGRectMake(224, 0, 135, 28)];
        [self addSubview:_caption];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    bandsReused++;
}
- (void)applyLayoutAttributes:(UICollectionViewLayoutAttributes *)attributes {
    [super applyLayoutAttributes:attributes];
    if (attributes.representedElementCategory != UICollectionElementCategoryDecorationView ||
        ![attributes.representedElementKind isEqualToString:backgroundKind] ||
        attributes.zIndex != -10) failures++;
    NSInteger section = attributes.indexPath.section;
    self.backgroundColor = section % 2 ? [UIColor colorWithRed:0.85 green:0.9 blue:1 alpha:1] :
                                        [UIColor colorWithRed:0.83 green:0.95 blue:0.89 alpha:1];
    self.caption.text = [NSString stringWithFormat:@"Backdrop %ld", (long)section];
}
@end

@interface Heading : UICollectionReusableView
@property(nonatomic, strong) UILabel *caption;
@property(nonatomic) BOOL displayed;
@end

@implementation Heading
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        _caption = [[UILabel alloc] initWithFrame:CGRectMake(0, 0, 190, 28)];
        [self addSubview:_caption];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    if (self.displayed) failures++;
}
@end

@interface Row : UICollectionViewCell
@property(nonatomic, strong) UILabel *caption;
@property(nonatomic, strong) NSIndexPath *displayedPath;
@end

@implementation Row
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.backgroundColor = UIColor.whiteColor;
        _caption = [[UILabel alloc] initWithFrame:CGRectMake(6, 0, 320, pitch - 6)];
        [self.contentView addSubview:_caption];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    if (self.displayedPath) failures++;
}
@end

@interface Sections : UICollectionViewLayout
- (CGFloat)start:(NSInteger)section;
@end

@implementation Sections {
    CGFloat _starts[13];
}
- (void)prepareLayout {
    [super prepareLayout];
    for (NSInteger section = 0; section < sectionCount; section++) {
        _starts[section + 1] = _starts[section] + 36 +
            pitch * [self.collectionView numberOfItemsInSection:section];
    }
}
- (CGFloat)start:(NSInteger)section {
    return _starts[section];
}
- (CGSize)collectionViewContentSize {
    return CGSizeMake(390, _starts[sectionCount]);
}
- (UICollectionViewLayoutAttributes *)layoutAttributesForDecorationViewOfKind:(NSString *)kind
                                                                   atIndexPath:(NSIndexPath *)path {
    UICollectionViewLayoutAttributes *attrs =
        [UICollectionViewLayoutAttributes layoutAttributesForDecorationViewOfKind:kind withIndexPath:path];
    attrs.frame = CGRectMake(8, _starts[path.section], 374, _starts[path.section + 1] - _starts[path.section]);
    attrs.zIndex = -10;
    return attrs;
}
- (UICollectionViewLayoutAttributes *)layoutAttributesForItemAtIndexPath:(NSIndexPath *)path {
    UICollectionViewLayoutAttributes *attrs = [UICollectionViewLayoutAttributes layoutAttributesForCellWithIndexPath:path];
    attrs.frame = CGRectMake(24, _starts[path.section] + 32 + pitch * path.item, 342, pitch - 6);
    return attrs;
}
- (NSArray<UICollectionViewLayoutAttributes *> *)layoutAttributesForElementsInRect:(CGRect)rect {
    NSMutableArray *attributes = [NSMutableArray array];
    CGFloat minimum = rect.origin.y, maximum = minimum + rect.size.height;
    for (NSInteger section = 0; section < sectionCount; section++) {
        CGFloat start = _starts[section];
        if (_starts[section + 1] <= minimum || start >= maximum) continue;
        NSIndexPath *top = [NSIndexPath indexPathForItem:0 inSection:section];
        if (start + 28 > minimum) {
            UICollectionViewLayoutAttributes *heading =
                [UICollectionViewLayoutAttributes layoutAttributesForSupplementaryViewOfKind:headerKind withIndexPath:top];
            heading.frame = CGRectMake(24, start, 195, 28);
            heading.zIndex = 10;
            [attributes addObject:heading];
        }
        NSInteger first = MAX(0, (NSInteger)((minimum - start - 32) / pitch));
        NSInteger count = [self.collectionView numberOfItemsInSection:section];
        NSInteger past = MIN(count, (NSInteger)((maximum - start - 32) / pitch) + 1);
        for (NSInteger row = first; row < past; row++) {
            [attributes addObject:[self layoutAttributesForItemAtIndexPath:[NSIndexPath indexPathForItem:row inSection:section]]];
        }
        [attributes addObject:[self layoutAttributesForDecorationViewOfKind:backgroundKind atIndexPath:top]];
    }
    return attributes;
}
@end

@interface Decorations : NSObject <UICollectionViewDataSource, UICollectionViewDelegate>
@property(nonatomic, strong) UICollectionView *grid;
@property(nonatomic, strong) Sections *layout;
@property(nonatomic, strong) UILabel *status;
@property(nonatomic) NSInteger revision;
@property(nonatomic) NSInteger countCalls;
@end

@implementation Decorations
- (NSInteger)numberOfSectionsInCollectionView:(UICollectionView *)view {
    return sectionCount;
}
- (NSInteger)collectionView:(UICollectionView *)view numberOfItemsInSection:(NSInteger)section {
    self.countCalls++;
    return 1000 + (section == 7 ? self.revision : 0);
}
- (UICollectionViewCell *)collectionView:(UICollectionView *)view cellForItemAtIndexPath:(NSIndexPath *)path {
    Row *row = [view dequeueReusableCellWithReuseIdentifier:@"row" forIndexPath:path];
    row.caption.text = @"Waiting for display";
    return row;
}
- (UICollectionReusableView *)collectionView:(UICollectionView *)view
    viewForSupplementaryElementOfKind:(NSString *)kind atIndexPath:(NSIndexPath *)path {
    Heading *heading = [view dequeueReusableSupplementaryViewOfKind:kind withReuseIdentifier:@"heading" forIndexPath:path];
    heading.caption.text = @"Waiting for heading";
    return heading;
}
- (void)collectionView:(UICollectionView *)view willDisplayCell:(Row *)row forItemAtIndexPath:(NSIndexPath *)path {
    if (row.displayedPath) failures++;
    row.displayedPath = path;
    row.caption.text = [NSString stringWithFormat:@"Live %ld:%ld v%ld", (long)path.section, (long)path.item,
                        (long)(path.section == 7 ? self.revision : 0)];
}
- (void)collectionView:(UICollectionView *)view didEndDisplayingCell:(Row *)row forItemAtIndexPath:(NSIndexPath *)path {
    if (![row.displayedPath isEqual:path]) failures++;
    row.displayedPath = nil;
    cellsEnded++;
}
- (void)collectionView:(UICollectionView *)view willDisplaySupplementaryView:(Heading *)heading
          forElementKind:(NSString *)kind atIndexPath:(NSIndexPath *)path {
    if (heading.displayed || ![kind isEqualToString:headerKind]) failures++;
    heading.displayed = YES;
    heading.caption.text = [NSString stringWithFormat:@"Heading %ld", (long)path.section];
}
- (void)collectionView:(UICollectionView *)view didEndDisplayingSupplementaryView:(Heading *)heading
        forElementOfKind:(NSString *)kind atIndexPath:(NSIndexPath *)path {
    if (!heading.displayed || ![kind isEqualToString:headerKind]) failures++;
    heading.displayed = NO;
    headersEnded++;
}
- (void)collectionView:(UICollectionView *)view didSelectItemAtIndexPath:(NSIndexPath *)path {
    self.status.text = [NSString stringWithFormat:@"Selected %ld:%ld", (long)path.section, (long)path.item];
}
- (void)top:(id)sender {
    [self.grid setContentOffset:CGPointMake(0, 0) animated:NO];
    self.status.text = failures ? @"Lifecycle error" : @"At top";
}
- (void)jump:(id)sender {
    [self.grid setContentOffset:CGPointMake(0, [self.layout start:7]) animated:NO];
    self.status.text = cellsEnded > 0 && headersEnded > 0 && bandsReused > 0 && !failures ?
        @"Jumped with reuse" : @"Lifecycle error";
}
- (void)refresh:(id)sender {
    self.revision++;
    NSMutableIndexSet *sections = [NSMutableIndexSet indexSet];
    [sections addIndex:7];
    NSInteger before = self.countCalls;
    [self.grid reloadSections:sections];
    self.status.text = !failures && self.countCalls == before + 1 ? @"Reloaded 7" : @"Reload error";
}
- (NSInteger)decorationCreations { return bandsCreated; }
- (NSInteger)lifecycleFailures { return failures; }
@end

static UIButton *button(NSString *title, id target, SEL action, CGFloat x) {
    UIButton *b = [UIButton buttonWithType:UIButtonTypeSystem];
    b.frame = CGRectMake(x, 68, 100, 44);
    [b setTitle:title forState:UIControlStateNormal];
    [b setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [b addTarget:target action:action forControlEvents:UIControlEventTouchUpInside];
    return b;
}

static Decorations *controller;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    controller = [[Decorations alloc] init];
    controller.layout = [[Sections alloc] init];
    [controller.layout registerClass:Band.class forDecorationViewOfKind:backgroundKind];
    controller.grid = [[UICollectionView alloc] initWithFrame:CGRectMake(0, 126, 390, 176)
                                        collectionViewLayout:controller.layout];
    controller.grid.dataSource = controller;
    controller.grid.delegate = controller;
    [controller.grid registerClass:Row.class forCellWithReuseIdentifier:@"row"];
    [controller.grid registerClass:Heading.class forSupplementaryViewOfKind:headerKind withReuseIdentifier:@"heading"];
    controller.status = [[UILabel alloc] initWithFrame:CGRectMake(24, 20, 330, 40)];
    controller.status.text = @"Ready";
    [window addSubview:controller.status];
    [window addSubview:button(@"Top", controller, @selector(top:), 16)];
    [window addSubview:button(@"Jump", controller, @selector(jump:), 144)];
    [window addSubview:button(@"Refresh", controller, @selector(refresh:), 274)];
    [window addSubview:controller.grid];
    [window makeKeyAndVisible];
    return 0;
}
