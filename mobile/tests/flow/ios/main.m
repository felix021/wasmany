#import <UIKit/UIKit.h>

static NSString *const bandKind = @"FlowSectionBand";
static NSInteger bandCreated, bandReused, failures;
static UILabel *status;

@interface FlowAttributes : UICollectionViewLayoutAttributes
@end
@implementation FlowAttributes
@end

@interface FlowBand : UICollectionReusableView
@property(nonatomic, strong) UILabel *caption;
@end
@implementation FlowBand
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        bandCreated++;
        _caption = [[UILabel alloc] initWithFrame:CGRectMake(240, 0, 125, 28)];
        [self addSubview:_caption];
        self.backgroundColor = [UIColor colorWithRed:0.87 green:0.94 blue:1 alpha:1];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    bandReused++;
}
- (void)applyLayoutAttributes:(UICollectionViewLayoutAttributes *)attributes {
    [super applyLayoutAttributes:attributes];
    if (attributes.representedElementCategory != UICollectionElementCategoryDecorationView ||
        attributes.zIndex != -1) failures++;
    self.caption.text = [NSString stringWithFormat:@"Band %ld", (long)attributes.indexPath.section];
}
@end

@interface FlowCard : UICollectionViewCell
@property(nonatomic, strong) UILabel *caption;
@end
@implementation FlowCard
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.backgroundColor = UIColor.whiteColor;
        _caption = [[UILabel alloc] initWithFrame:CGRectMake(8, 0, 230, 36)];
        [self.contentView addSubview:_caption];
    }
    return self;
}
- (void)applyLayoutAttributes:(UICollectionViewLayoutAttributes *)attributes {
    [super applyLayoutAttributes:attributes];
    if (![attributes isKindOfClass:FlowAttributes.class] || attributes.zIndex != 2) failures++;
}
@end

@interface FlowHeading : UICollectionReusableView
@property(nonatomic, strong) UILabel *caption;
@end
@implementation FlowHeading
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        _caption = [[UILabel alloc] initWithFrame:CGRectMake(0, 0, 230, 30)];
        [self addSubview:_caption];
    }
    return self;
}
@end

@interface SectionFlow : UICollectionViewFlowLayout
@property(nonatomic) BOOL flipped;
@property(nonatomic) NSInteger preparations;
@property(nonatomic) NSInteger elementQueries;
@property(nonatomic) NSInteger largestBaseQuery;
- (CGFloat)startOfSection:(NSInteger)section;
@end

@implementation SectionFlow
+ (Class)layoutAttributesClass {
    return FlowAttributes.class;
}
- (void)prepareLayout {
    [super prepareLayout];
    self.preparations++;
}
- (BOOL)shouldInvalidateLayoutForBoundsChange:(CGRect)bounds {
    return [super shouldInvalidateLayoutForBoundsChange:bounds];
}
- (CGSize)collectionViewContentSize {
    CGSize size = [super collectionViewContentSize];
    size.height += 16;
    return size;
}
- (CGFloat)startOfSection:(NSInteger)section {
    NSIndexPath *path = [NSIndexPath indexPathForItem:0 inSection:section];
    return [super layoutAttributesForSupplementaryViewOfKind:UICollectionElementKindSectionHeader
                                                  atIndexPath:path].frame.origin.y;
}
- (UICollectionViewLayoutAttributes *)offsetCard:(UICollectionViewLayoutAttributes *)base {
    UICollectionViewLayoutAttributes *attributes = [base copy];
    CGRect frame = attributes.frame;
    frame.origin.x += self.flipped ? 34 : 12;
    attributes.frame = frame;
    attributes.zIndex = 2;
    return attributes;
}
- (UICollectionViewLayoutAttributes *)layoutAttributesForItemAtIndexPath:(NSIndexPath *)path {
    return [self offsetCard:[super layoutAttributesForItemAtIndexPath:path]];
}
- (NSArray<UICollectionViewLayoutAttributes *> *)layoutAttributesForElementsInRect:(CGRect)rect {
    self.elementQueries++;
    NSArray *base = [super layoutAttributesForElementsInRect:rect];
    self.largestBaseQuery = MAX(self.largestBaseQuery, (NSInteger)base.count);
    NSMutableArray *items = [NSMutableArray array];
    NSMutableIndexSet *sections = [NSMutableIndexSet indexSet];
    for (UICollectionViewLayoutAttributes *attributes in base) {
        if (![attributes isKindOfClass:FlowAttributes.class]) failures++;
        if (attributes.representedElementCategory == UICollectionElementCategoryCell) {
            [items addObject:[self offsetCard:attributes]];
        } else {
            [items addObject:attributes];
        }
        NSUInteger section = attributes.indexPath.section;
        if ([sections containsIndex:section]) continue;
        [sections addIndex:section];
        NSIndexPath *top = [NSIndexPath indexPathForItem:0 inSection:section];
        CGFloat y = [self startOfSection:section];
        CGFloat end = [super layoutAttributesForSupplementaryViewOfKind:UICollectionElementKindSectionFooter
                                                           atIndexPath:top].frame.origin.y + 20;
        UICollectionViewLayoutAttributes *band =
            [FlowAttributes layoutAttributesForDecorationViewOfKind:bandKind withIndexPath:top];
        band.frame = CGRectMake(6, y, 378, end - y);
        band.zIndex = -1;
        [items addObject:band];
    }
    return items;
}
@end

@interface FlowSource : NSObject <UICollectionViewDataSource, UICollectionViewDelegate>
@property(nonatomic, strong) UICollectionView *grid;
@property(nonatomic, strong) SectionFlow *layout;
@property(nonatomic) NSInteger countRequests;
@end
@implementation FlowSource
- (NSInteger)numberOfSectionsInCollectionView:(UICollectionView *)view { return 10; }
- (NSInteger)collectionView:(UICollectionView *)view numberOfItemsInSection:(NSInteger)section {
    self.countRequests++;
    return 1000;
}
- (UICollectionViewCell *)collectionView:(UICollectionView *)view cellForItemAtIndexPath:(NSIndexPath *)path {
    FlowCard *card = [view dequeueReusableCellWithReuseIdentifier:@"card" forIndexPath:path];
    card.caption.text = [NSString stringWithFormat:@"Flow %ld:%ld", (long)path.section, (long)path.item];
    return card;
}
- (UICollectionReusableView *)collectionView:(UICollectionView *)view
           viewForSupplementaryElementOfKind:(NSString *)kind atIndexPath:(NSIndexPath *)path {
    FlowHeading *heading = [view dequeueReusableSupplementaryViewOfKind:kind withReuseIdentifier:@"heading" forIndexPath:path];
    heading.caption.text = [NSString stringWithFormat:@"%@ %ld",
        [kind isEqualToString:UICollectionElementKindSectionHeader] ? @"Header" : @"Footer", (long)path.section];
    return heading;
}
- (void)collectionView:(UICollectionView *)view didSelectItemAtIndexPath:(NSIndexPath *)path {
    status.text = [NSString stringWithFormat:@"Selected %ld:%ld", (long)path.section, (long)path.item];
}
- (void)jump:(id)sender {
    CGFloat y = [self.layout startOfSection:7];
    [self.grid setContentOffset:CGPointMake(0, y) animated:NO];
    status.text = !failures && bandReused > 0 && self.countRequests == 10 ? @"Jumped with reuse" : @"Layout error";
}
- (void)flip:(id)sender {
    self.layout.flipped = !self.layout.flipped;
    [self.layout invalidateLayout];
    [self.grid layoutIfNeeded];
    status.text = failures ? @"Layout error" : (self.layout.flipped ? @"Shifted" : @"Restored");
}
- (void)top:(id)sender {
    [self.grid setContentOffset:CGPointMake(0, 0) animated:NO];
    status.text = failures ? @"Layout error" : @"At top";
}
- (NSInteger)decorationCreations { return bandCreated; }
- (NSInteger)geometryFailures { return failures; }
@end

static UIButton *button(NSString *title, id target, SEL action, CGFloat x) {
    UIButton *b = [UIButton buttonWithType:UIButtonTypeSystem];
    b.frame = CGRectMake(x, 68, 100, 44);
    [b setTitle:title forState:UIControlStateNormal];
    [b setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [b addTarget:target action:action forControlEvents:UIControlEventTouchUpInside];
    return b;
}

static FlowSource *source;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    source = [[FlowSource alloc] init];
    source.layout = [[SectionFlow alloc] init];
    source.layout.itemSize = CGSizeMake(300, 36);
    source.layout.sectionInset = UIEdgeInsetsMake(12, 16, 12, 16);
    source.layout.minimumLineSpacing = 8;
    source.layout.headerReferenceSize = CGSizeMake(390, 30);
    source.layout.footerReferenceSize = CGSizeMake(390, 20);
    [source.layout registerClass:FlowBand.class forDecorationViewOfKind:bandKind];
    source.grid = [[UICollectionView alloc] initWithFrame:CGRectMake(0, 126, 390, 184)
                                     collectionViewLayout:source.layout];
    source.grid.dataSource = source;
    source.grid.delegate = source;
    [source.grid registerClass:FlowCard.class forCellWithReuseIdentifier:@"card"];
    [source.grid registerClass:FlowHeading.class forSupplementaryViewOfKind:UICollectionElementKindSectionHeader
                withReuseIdentifier:@"heading"];
    [source.grid registerClass:FlowHeading.class forSupplementaryViewOfKind:UICollectionElementKindSectionFooter
                withReuseIdentifier:@"heading"];
    status = [[UILabel alloc] initWithFrame:CGRectMake(24, 20, 330, 40)];
    status.text = @"Ready";
    [window addSubview:status];
    [window addSubview:button(@"Top", source, @selector(top:), 16)];
    [window addSubview:button(@"Jump", source, @selector(jump:), 144)];
    [window addSubview:button(@"Shift", source, @selector(flip:), 274)];
    [window addSubview:source.grid];
    [window makeKeyAndVisible];
    return 0;
}
