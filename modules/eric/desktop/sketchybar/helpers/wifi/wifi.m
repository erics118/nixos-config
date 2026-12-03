// the bar's wifi status, run from inside SketchybarWifi.app
// macos shares the ssid only with an app bundle that has location access
// no argument: prints {"power", "name", "strength"} as json
// authorize: shows the location prompt, once per signing identity
#import <AppKit/AppKit.h>
#import <CoreLocation/CoreLocation.h>
#import <CoreWLAN/CoreWLAN.h>

@interface Watcher : NSObject <CLLocationManagerDelegate>
@property(strong) CLLocationManager *manager;
@property int callbacks;
@end

@implementation Watcher
- (void)locationManagerDidChangeAuthorization:(CLLocationManager *)manager {
  self.callbacks++;
}
@end

static void spin(double seconds, BOOL (^done)(void)) {
  NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:seconds];
  while (!done() && deadline.timeIntervalSinceNow > 0) {
    [NSRunLoop.currentRunLoop runMode:NSDefaultRunLoopMode
                           beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.05]];
  }
}

static BOOL authorized(CLLocationManager *manager) {
  CLAuthorizationStatus status = manager.authorizationStatus;
  // 4 is when-in-use, which the macos sdk marks unavailable but a grant can still report
  return status == kCLAuthorizationStatusAuthorizedAlways || status == 4;
}

int main(int argc, char **argv) {
  @autoreleasepool {
    BOOL authorize = argc > 1 && strcmp(argv[1], "authorize") == 0;

    // never hang the bar, and give a person time to answer the prompt
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (authorize ? 130 : 10) * NSEC_PER_SEC),
                   dispatch_get_global_queue(QOS_CLASS_DEFAULT, 0), ^{
                     exit(1);
                   });

    // corewlan redacts the ssid until the process has checked in as an app
    [NSApplication.sharedApplication setActivationPolicy:NSApplicationActivationPolicyAccessory];

    Watcher *watcher = [Watcher new];
    watcher.manager = [CLLocationManager new];
    watcher.manager.delegate = watcher;
    // the first callback can still say not determined, and the ssid stays redacted until the real one
    spin(2, ^BOOL {
      return watcher.callbacks > 0 &&
             watcher.manager.authorizationStatus != kCLAuthorizationStatusNotDetermined;
    });

    if (authorize) {
      if (watcher.manager.authorizationStatus == kCLAuthorizationStatusNotDetermined) {
        [NSApp activateIgnoringOtherApps:YES];
        [watcher.manager requestWhenInUseAuthorization];
        // a location request also triggers the prompt where the authorization request alone does not
        [watcher.manager startUpdatingLocation];
        spin(120, ^BOOL {
          return watcher.manager.authorizationStatus != kCLAuthorizationStatusNotDetermined;
        });
        [watcher.manager stopUpdatingLocation];
      }
      puts(authorized(watcher.manager) ? "authorized" : "not authorized");
      return authorized(watcher.manager) ? 0 : 1;
    }

    if (!authorized(watcher.manager)) {
      fputs("location access not granted, run sketchybar-wifi authorize\n", stderr);
    }

    CWInterface *interface = CWWiFiClient.sharedWiFiClient.interface;
    NSInteger rssi = interface.rssiValue;
    NSDictionary *status = @{
      @"power" : @(interface.powerOn),
      @"name" : interface.ssid ?: @"",
      // rssi is 0 when not associated
      // (rssi + 90) / 60 is corewifi's signalStrength, whose cutoffs the wifi symbol matches
      @"strength" : @(rssi == 0 ? 0 : (rssi + 90) / 60.0),
    };
    NSData *json = [NSJSONSerialization dataWithJSONObject:status options:0 error:nil];
    fwrite(json.bytes, 1, json.length, stdout);
    return 0;
  }
}
