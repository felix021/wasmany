#import <UIKit/UIKit.h>

static NSInteger createdHeaders, createdFooters, reusedHeaders, reusedFooters;
static UILabel *status;

@interface Band : UICollectionReusableView
@property(nonatomic, strong) UILabel *caption;
@end

@implementation Band
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        _caption = [[UILabel alloc] initWithFrame:self.bounds];
        [self addSubview:_caption];
    }
    return self;
}
- (void)applyLayoutAttributes:(UICollectionViewLayoutAttributes *)attributes {
    [super applyLayoutAttributes:attributes];
    self.caption.frame = self.bounds;
}
@end

@interface HeaderBand : Band
@end
@implementation HeaderBand
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        createdHeaders++;
        self.backgroundColor = [UIColor colorWithWhite:0.95 alpha:1];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    reusedHeaders++;
}
@end

@interface FooterBand : Band
@end
@implementation FooterBand
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        createdFooters++;
        self.backgroundColor = [UIColor colorWithWhite:0.97 alpha:1];
    }
    return self;
}
- (void)prepareForReuse {
    [super prepareForReuse];
    reusedFooters++;
}
@end

@interface Tile : UICollectionViewCell
@property(nonatomic, strong) UILabel *caption;
@end
@implementation Tile
- (instancetype)initWithFrame:(CGRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        _caption = [[UILabel alloc] initWithFrame:self.contentView.bounds];
        [self.contentView addSubview:_caption];
    }
    return self;
}
@end

@interface Sections : NSObject <UICollectionViewDataSource, UICollectionViewDelegateFlowLayout>
@property(nonatomic, strong) UICollectionView *grid;
@end

@implementation Sections
- (NSInteger)numberOfSectionsInCollectionView:(UICollectionView *)grid {
    return 3;
}
- (NSInteger)collectionView:(UICollectionView *)grid numberOfItemsInSection:(NSInteger)section {
    const NSInteger counts[] = {4, 0, 5000};
    return counts[section];
}
- (CGSize)collectionView:(UICollectionView *)grid layout:(UICollectionViewLayout *)layout
        referenceSizeForHeaderInSection:(NSInteger)section {
    const CGFloat heights[] = {30, 24, 40};
    return CGSizeMake(1, heights[section]);
}
- (UICollectionReusableView *)collectionView:(UICollectionView *)grid
                    viewForSupplementaryElementOfKind:(NSString *)kind atIndexPath:(NSIndexPath *)index {
    Band *band = [grid dequeueReusableSupplementaryViewOfKind:kind
                    withReuseIdentifier:@"band" forIndexPath:index];
    NSString *name = [kind isEqualToString:UICollectionElementKindSectionHeader] ? @"Header" : @"Footer";
    band.caption.frame = band.bounds;
    band.caption.text = [NSString stringWithFormat:@"%@ %ld", name, (long)index.section];
    return band;
}
- (UICollectionViewCell *)collectionView:(UICollectionView *)grid cellForItemAtIndexPath:(NSIndexPath *)index {
    Tile *tile = [grid dequeueReusableCellWithReuseIdentifier:@"tile" forIndexPath:index];
    tile.caption.text = [NSString stringWithFormat:@"Tile %ld / %ld", (long)index.section, (long)index.item];
    return tile;
}
- (void)collectionView:(UICollectionView *)grid didSelectItemAtIndexPath:(NSIndexPath *)index {
    status.text = [NSString stringWithFormat:@"Selected %ld / %ld", (long)index.section, (long)index.item];
    [grid deselectItemAtIndexPath:index animated:NO];
}
- (void)jump:(UIButton *)sender {
    [self.grid scrollToItemAtIndexPath:[NSIndexPath indexPathForItem:4 inSection:2]
                      atScrollPosition:UICollectionViewScrollPositionCenteredVertically animated:NO];
}
- (void)end:(UIButton *)sender {
    [self.grid setContentOffset:CGPointMake(0, self.grid.contentSize.height - self.grid.bounds.size.height)
                       animated:NO];
    status.text = [NSString stringWithFormat:@"Reused H%ld F%ld", (long)reusedHeaders, (long)reusedFooters];
}
@end

static UIButton *button(NSString *title, id target, SEL action, CGFloat x) {
    UIButton *b = [UIButton buttonWithType:UIButtonTypeSystem];
    b.frame = CGRectMake(x, 20, 68, 44);
    [b setTitle:title forState:UIControlStateNormal];
    [b setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [b addTarget:target action:action forControlEvents:UIControlEventTouchUpInside];
    return b;
}

static Sections *sections;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    status = [[UILabel alloc] initWithFrame:CGRectMake(16, 20, 226, 44)];
    [window addSubview:status];

    UICollectionViewFlowLayout *layout = [[UICollectionViewFlowLayout alloc] init];
    layout.itemSize = CGSizeMake(170, 40);
    layout.footerReferenceSize = CGSizeMake(1, 18);
    layout.sectionHeadersPinToVisibleBounds = YES;
    layout.sectionInset = UIEdgeInsetsMake(8, 10, 8, 10);
    layout.minimumLineSpacing = 6;
    layout.minimumInteritemSpacing = 10;

    sections = [[Sections alloc] init];
    sections.grid = [[UICollectionView alloc] initWithFrame:CGRectMake(0, 75, 390, 232)
                                        collectionViewLayout:layout];
    sections.grid.dataSource = sections;
    sections.grid.delegate = sections;
    [sections.grid registerClass:Tile.class forCellWithReuseIdentifier:@"tile"];
    [sections.grid registerClass:HeaderBand.class
        forSupplementaryViewOfKind:UICollectionElementKindSectionHeader withReuseIdentifier:@"band"];
    [sections.grid registerClass:FooterBand.class
        forSupplementaryViewOfKind:UICollectionElementKindSectionFooter withReuseIdentifier:@"band"];
    [window addSubview:sections.grid];
    [window addSubview:button(@"Jump", sections, @selector(jump:), 242)];
    [window addSubview:button(@"End", sections, @selector(end:), 313)];
    [sections.grid reloadData];
    status.text = [NSString stringWithFormat:@"Created H%ld F%ld", (long)createdHeaders, (long)createdFooters];
    [window makeKeyAndVisible];
    return 0;
}
