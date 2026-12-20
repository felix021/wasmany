#import <UIKit/UIKit.h>
#include <sqlite3.h>

static UILabel *status;
static const char message[] = "café";
static const unsigned char payload[] = {0, 0xff, 0x41, 0, 0x81};

@interface DatabaseSample : NSObject
@property(nonatomic, strong) NSURL *directory;
@end

@implementation DatabaseSample
- (NSString *)databasePath {
    return [self.directory URLByAppendingPathComponent:@"records.sqlite"].path;
}
- (BOOL)hasExpectedRecord {
    sqlite3 *db = NULL;
    sqlite3_stmt *stmt = NULL;
    int rc = sqlite3_open_v2(self.databasePath.UTF8String, &db, SQLITE_OPEN_READONLY, NULL);
    BOOL valid = NO;
    if (rc == SQLITE_OK &&
        sqlite3_prepare_v2(db, "SELECT id, name, payload FROM records ORDER BY id", -1, &stmt, NULL) == SQLITE_OK &&
        sqlite3_step(stmt) == SQLITE_ROW &&
        sqlite3_column_int(stmt, 0) == 1 &&
        sqlite3_column_bytes(stmt, 1) == sizeof(message) - 1 &&
        memcmp(sqlite3_column_text(stmt, 1), message, sizeof(message) - 1) == 0 &&
        sqlite3_column_bytes(stmt, 2) == sizeof(payload) &&
        memcmp(sqlite3_column_blob(stmt, 2), payload, sizeof(payload)) == 0) {
        valid = sqlite3_step(stmt) == SQLITE_DONE;
    }
    sqlite3_finalize(stmt);
    sqlite3_close(db);
    return valid;
}
- (void)save:(UIButton *)sender {
    if ([self hasExpectedRecord]) {
        status.text = @"Saved 1 record, rollback OK";
        return;
    }
    NSError *error = nil;
    if (![NSFileManager.defaultManager createDirectoryAtURL:self.directory withIntermediateDirectories:YES attributes:nil error:&error]) {
        status.text = [NSString stringWithFormat:@"Directory error %ld", (long)error.code];
        return;
    }
    sqlite3 *db = NULL;
    sqlite3_stmt *insert = NULL;
    int rc = sqlite3_open(self.databasePath.UTF8String, &db);
    if (rc == SQLITE_OK) {
        rc = sqlite3_exec(db, "BEGIN; CREATE TABLE records(id INTEGER PRIMARY KEY, name TEXT, payload BLOB);",
                          NULL, NULL, NULL);
    }
    if (rc == SQLITE_OK) rc = sqlite3_prepare_v2(db, "INSERT INTO records VALUES (?, ?, ?)", -1, &insert, NULL);
    if (rc == SQLITE_OK) rc = sqlite3_bind_int(insert, 1, 1);
    if (rc == SQLITE_OK) rc = sqlite3_bind_text(insert, 2, message, -1, SQLITE_STATIC);
    if (rc == SQLITE_OK) rc = sqlite3_bind_blob(insert, 3, payload, sizeof(payload), SQLITE_STATIC);
    if (rc == SQLITE_OK) rc = sqlite3_step(insert) == SQLITE_DONE ? SQLITE_OK : SQLITE_ERROR;
    if (rc == SQLITE_OK) rc = sqlite3_reset(insert);
    if (rc == SQLITE_OK) rc = sqlite3_exec(db, "COMMIT", NULL, NULL, NULL);
    if (rc == SQLITE_OK) rc = sqlite3_exec(db, "BEGIN", NULL, NULL, NULL);
    if (rc == SQLITE_OK) rc = sqlite3_bind_int(insert, 1, 2);
    if (rc == SQLITE_OK) rc = sqlite3_step(insert) == SQLITE_DONE ? SQLITE_OK : SQLITE_ERROR;
    if (rc == SQLITE_OK) rc = sqlite3_exec(db, "ROLLBACK", NULL, NULL, NULL);
    if (rc == SQLITE_OK) {
        int closeResult = sqlite3_close(db);
        if (closeResult != SQLITE_BUSY) {
            rc = SQLITE_ERROR;
            if (closeResult == SQLITE_OK) {
                db = NULL;
                insert = NULL;
            }
        }
    }
    sqlite3_finalize(insert);
    if (sqlite3_close(db) != SQLITE_OK) rc = SQLITE_ERROR;
    if (rc == SQLITE_OK && [self hasExpectedRecord]) {
        status.text = @"Saved 1 record, rollback OK";
    } else {
        status.text = [NSString stringWithFormat:@"Save failed (%d)", rc];
    }
}
- (void)load {
    if (![NSFileManager.defaultManager fileExistsAtPath:self.databasePath]) {
        status.text = @"Fresh database";
    } else if ([self hasExpectedRecord]) {
        status.text = @"Restored 1 record: café";
    } else {
        status.text = @"Invalid database contents";
    }
}
@end

static DatabaseSample *sample;

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    sample = [[DatabaseSample alloc] init];
    sample.directory = [NSFileManager.defaultManager URLsForDirectory:NSApplicationSupportDirectory inDomains:NSUserDomainMask].firstObject;

    status = [[UILabel alloc] initWithFrame:CGRectMake(20, 22, 350, 42)];
    [window addSubview:status];
    UIButton *save = [UIButton buttonWithType:UIButtonTypeSystem];
    save.frame = CGRectMake(20, 80, 150, 48);
    [save setTitle:@"Save records" forState:UIControlStateNormal];
    [save setTitleColor:UIColor.blueColor forState:UIControlStateNormal];
    [save addTarget:sample action:@selector(save:) forControlEvents:UIControlEventTouchUpInside];
    [window addSubview:save];
    [sample load];
    [window makeKeyAndVisible];
    return 0;
}
