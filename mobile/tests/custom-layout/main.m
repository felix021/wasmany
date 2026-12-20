#import <UIKit/UIKit.h>

static NSInteger created, reused, applied, prepared, queried;
static UILabel *status;

@interface Card : UICollectionViewCell
@property(nonatomic, strong) UILabel *caption;
@end

@implementation Card
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        created++;
        _caption = [[UILabel alloc] initWithFrame:self.contentView.bounds];
        [self.contentView addSubview:_caption];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    reused++;
}
- (void)applyLayoutAttributes:(UICollectionViewLayoutAttributes *)attributes {
    [super applyLayoutAttributes:attributes];
    applied++;
    self.caption.frame = self.contentView.bounds;
}
@end

@interface CardsLayout : UICollectionViewLayout
@property(nonatomic) BOOL flipped;
@property(nonatomic) CGFloat width;
@property(nonatomic) NSInteger count;
@property(nonatomic, strong) NSMutableDictionary<NSIndexPath *, UICollectionViewLayoutAttributes *> *cached;
@end

@implementation CardsLayout
- (CGFloat)stride {
    return self.flipped ? 116 : 96;
}
- (void)prepareLayout {
    [super prepareLayout];
    prepared++;
    self.width = self.collectionView.bounds.size.width;
    self.count = [self.collectionView numberOfItemsInSection:0];
    self.cached = [NSMutableDictionary dictionary];
}
- (CGSize)collectionViewContentSize {
    return CGSizeMake(self.width, ((self.count + 2) / 3) * self.stride);
}
- (BOOL)shouldInvalidateLayoutForBoundsChange:(CGRect)newBounds {
    return newBounds.size.width != self.width;
}
- (UICollectionViewLayoutAttributes *)layoutAttributesForItemAtIndexPath:(NSIndexPath *)index {
    if (index.section != 0 || index.item >= self.count) return nil;
    UICollectionViewLayoutAttributes *cached = self.cached[index];
    if (cached) return cached;
    CGFloat y = (index.item / 3) * self.stride + 8;
    CGFloat wide = MAX(1, (self.width - 70) / 2);
    CGFloat narrow = wide + 6;
    BOOL full = index.item % 3 == 0;
    CGRect frame;
    if (full) {
        frame = CGRectMake(self.flipped ? 48 + narrow : 16, y, wide, 80);
    } else {
        frame = CGRectMake(self.flipped ? 16 : 48 + wide,
                           y + (index.item % 3 == 2 ? 42 : 0), narrow, 34);
    }
    UICollectionViewLayoutAttributes *attr =
        [UICollectionViewLayoutAttributes layoutAttributesForCellWithIndexPath:index];
    if (full) {
        attr.frame = frame;
    } else {
        attr.center = CGPointMake(frame.origin.x + frame.size.width / 2,
                                  frame.origin.y + frame.size.height / 2);
        attr.size = frame.size;
    }
    attr.zIndex = full ? 1 : 0;
    self.cached[index] = attr;
    return attr;
}
- (NSArray<UICollectionViewLayoutAttributes *> *)layoutAttributesForElementsInRect:(CGRect)rect {
    queried++;
    NSMutableArray *items = [NSMutableArray array];
    CGFloat minY = rect.origin.y, maxY = minY + rect.size.height;
    NSInteger first = MAX(0, (NSInteger)(minY / self.stride));
    NSInteger past = MIN((self.count + 2) / 3, (NSInteger)(maxY / self.stride) + 1);
    for (NSInteger group = first; group < past; group++) {
        for (NSInteger slot = 2; slot >= 0; slot--) {
            NSIndexPath *path = [NSIndexPath indexPathForItem:group * 3 + slot inSection:0];
            UICollectionViewLayoutAttributes *attr = [self layoutAttributesForItemAtIndexPath:path];
            if (!attr) continue;
            CGRect frame = attr.frame;
            if (frame.origin.y + frame.size.height > minY && frame.origin.y < maxY) {
                [items addObject:attr];
            }
        }
    }
    return items;
}
@end

@interface Cards : NSObject <UICollectionViewDataSource, UICollectionViewDelegate>
@property(nonatomic, strong) UICollectionView *grid;
@property(nonatomic, strong) CardsLayout *layout;
@end

@implementation Cards
- (NSInteger)collectionView:(UICollectionView *)grid numberOfItemsInSection:(NSInteger)section {
    return 10000;
}
- (UICollectionViewCell *)collectionView:(UICollectionView *)grid
                  cellForItemAtIndexPath:(NSIndexPath *)index {
    Card *card = [grid dequeueReusableCellWithReuseIdentifier:@"card" forIndexPath:index];
    card.caption.text = [NSString stringWithFormat:@"Card %ld", (long)index.item];
    return card;
}
- (void)collectionView:(UICollectionView *)grid didSelectItemAtIndexPath:(NSIndexPath *)index {
    status.text = [NSString stringWithFormat:@"Selected %ld, reused %ld",
                   (long)index.item, (long)reused];
    [grid deselectItemAtIndexPath:index animated:NO];
}
- (void)jump:(UIButton *)sender {
    [self.grid scrollToItemAtIndexPath:[NSIndexPath indexPathForItem:6000 inSection:0]
                      atScrollPosition:UICollectionViewScrollPositionTop animated:NO];
}
- (void)flip:(UIButton *)sender {
    self.layout.flipped = !self.layout.flipped;
    [self.layout invalidateLayout];
    [self.grid layoutIfNeeded];
    status.text = self.layout.flipped ? @"Flipped" : @"Normal";
}
@end

static UIButton *button(NSString *text, id target, SEL action, CGFloat x) {
    UIButton *b = [UIButton buttonWithType:UIButtonTypeSystem];
    b.frame = CGRectMake(x, 20, 68, 44);
    [b setTitle:text forState:UIControlStateNormal];
    [b setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [b addTarget:target action:action forControlEvents:UIControlEventTouchUpInside];
    return b;
}

static Cards *cards;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(16, 20, 225, 44)];
    status.font = [UIFont systemFontOfSize:14];
    [window addSubview:status];
    cards = [[Cards alloc] init];
    cards.layout = [[CardsLayout alloc] init];
    cards.grid = [[UICollectionView alloc] initWithFrame:CGRectMake(0, 76, 390, 240)
                                   collectionViewLayout:cards.layout];
    cards.grid.delegate = cards;
    cards.grid.dataSource = cards;
    [cards.grid registerClass:Card.class forCellWithReuseIdentifier:@"card"];
    [window addSubview:cards.grid];
    [window addSubview:button(@"Jump", cards, @selector(jump:), 242)];
    [window addSubview:button(@"Flip", cards, @selector(flip:), 313)];
    [cards.grid reloadData];
    status.text = [NSString stringWithFormat:@"Prepared %ld, queried %ld, created %ld, applied %ld",
                   (long)prepared, (long)queried, (long)created, (long)applied];
    NSIndexPath *first = [NSIndexPath indexPathForItem:0 inSection:0];
    NSIndexPath *same = [NSIndexPath indexPathForItem:0 inSection:0];
    if (![first isEqual:same] ||
        [cards.layout layoutAttributesForItemAtIndexPath:first] != [cards.layout layoutAttributesForItemAtIndexPath:same]) {
        status.text = @"Attribute cache missed";
    }
    [window makeKeyAndVisible];
    return 0;
}
