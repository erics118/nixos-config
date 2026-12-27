{ inputs, ... }: {
  flake.modules.darwin.base = { pkgs, ... }: {
    imports = [
      inputs.home-manager.darwinModules.home-manager
      inputs.sops-nix.darwinModules.sops
    ];

    # /nix volume hardening (spotlight, fseventsd, finder), plus disabling duetexpertd
    system.activationScripts.postActivation.text = ''
      # disable fseventsd on /nix volume
      mkdir -p /nix/.fseventsd
      test -e /nix/.fseventsd/no_log || touch /nix/.fseventsd/no_log
      # tell spotlight never to index /nix
      test -e /nix/.metadata_never_index || touch /nix/.metadata_never_index
      # hide /nix from Finder
      chflags hidden /nix
      # disable duetexpertd, app-prediction daemon that pins a cpu core, unused with siri off
      # resetting its store does not hold, since the store rebuilds within hours
      duetuid=$(id -u eric)
      launchctl bootout gui/"$duetuid"/com.apple.duetexpertd 2>/dev/null || true
      launchctl disable gui/"$duetuid"/com.apple.duetexpertd 2>/dev/null || true
      # keep ~/dev on spotlight's search privacy list, since .metadata_never_index does nothing on a folder
      # reading the list takes root and full disk access for the terminal
      spotlight=/System/Volumes/Data/.Spotlight-V100/VolumeConfiguration.plist
      if ! excluded=$(/usr/libexec/PlistBuddy -c "Print :Exclusions" "$spotlight" 2>/dev/null); then
        echo "spotlight: can't read the search privacy list, give the terminal full disk access" >&2
      elif ! printf '%s\n' "$excluded" | grep -qxF "    /Users/eric/dev"; then
        /usr/libexec/PlistBuddy -c "Add :Exclusions: string /Users/eric/dev" "$spotlight"
        /usr/bin/killall mds || true
      fi
    '';

    # keys only, since macos accepts passwords by default. ssh-server.nix does the same on nixos
    services.openssh.extraConfig = ''
      PasswordAuthentication no
      KbdInteractiveAuthentication no
    '';

    # skip evaluating the darwin option docs for the html manual and darwin-help
    documentation.doc.enable = false;

    users.users.eric = {
      name = "eric";
      home = "/Users/eric";
      shell = pkgs.zsh;
    };

    nix.settings.trusted-users = [
      "@admin"
      "eric"
    ];

    system = {
      checks.verifyNixPath = false;
      primaryUser = "eric";
      stateVersion = 5;

      defaults = {
        CustomUserPreferences = {
          # ignore apple remote desktop (interferes with touch id sudo)
          "com.apple.security.authorization".ignoreArd = true;
          # window corner radius in points, 1 is effectively square corners
          NSGlobalDomain.NSConvolutionOverride1 = 1.0;
          # ask to keep changes when closing documents
          NSGlobalDomain.NSCloseAlwaysConfirmsChanges = true;
          NSGlobalDomain.WebAutomaticSpellingCorrectionEnabled = false;
          # liquid glass tint sliders
          NSGlobalDomain.NSGlassTintAmount = 0.5;
          NSGlobalDomain.NSGlassBuddyTintAmount = 0.5;
          # no .DS_Store files on network shares or usb drives
          "com.apple.desktopservices" = {
            DSDontWriteNetworkStores = true;
            DSDontWriteUSBStores = true;
          };
          # not system.defaults.dock, which restarts Dock every activation and drops yabai pip windows to 0,0
          # so changes here apply at the next Dock restart or login
          "com.apple.dock" = {
            autohide = true;
            autohide-delay = 0.2;
            minimize-to-application = true;
            # keep spaces in a fixed order for the tiling wm
            mru-spaces = false;
            show-recents = false;
            showhidden = true;
            tilesize = 50;
            # display sleep
            wvous-br-corner = 10;
            # modifier held for the bottom-right hot corner
            wvous-br-modifier = 1966080;
            # the tile records system.defaults.dock.persistent-apps builds from app paths
            persistent-apps =
              map
                (app: {
                  tile-data.file-data = {
                    _CFURLString = app;
                    _CFURLStringType = 0;
                  };
                })
                [
                  "/Applications/Fantastical.app"
                  "/Applications/Todoist.app"
                  "/Applications/Notion.app"
                  "/System/Applications/Messages.app"
                  "/Applications/Firefox Developer Edition.app"
                  "/Applications/Rex.app"
                  "/Applications/Slack.app"
                  "/Applications/Spotify.app"
                ];
            # the tile records system.defaults.dock.persistent-others builds from folder paths
            # arrangement 1 sorts by name, 2 by date added; showas 0 is automatic, 1 is fan
            persistent-others =
              map
                (folder: {
                  tile-data = {
                    inherit (folder) arrangement showas;
                    displayas = 0;
                    file-data = {
                      _CFURLString = "file://${folder.path}/";
                      _CFURLStringType = 15;
                    };
                  };
                  tile-type = "directory-tile";
                })
                [
                  {
                    path = "/Users/eric/Documents/cornell/fa26";
                    arrangement = 1;
                    showas = 0;
                  }
                  {
                    path = "/Users/eric/Documents";
                    arrangement = 1;
                    showas = 1;
                  }
                  {
                    path = "/Users/eric/Downloads";
                    arrangement = 2;
                    showas = 1;
                  }
                ];
          };
          # document icons in window title bars. macos protects this domain, so the
          # write may need full disk access for the activation
          "com.apple.universalaccess".showWindowTitlebarIcons = true;
        };

        CustomSystemPreferences = {
          # app store app auto-updates; AutoUpdate lives in the system domain, not the user's
          "com.apple.commerce".AutoUpdate = true;
        };

        NSGlobalDomain = {
          AppleICUForce24HourTime = true;
          AppleIconAppearanceTheme = "RegularDark";
          AppleInterfaceStyle = "Dark";
          ApplePressAndHoldEnabled = false;
          AppleReduceDesktopTinting = true;
          AppleScrollerPagingBehavior = true;
          AppleShowAllExtensions = true;
          AppleShowScrollBars = "WhenScrolling";
          AppleTemperatureUnit = "Celsius";
          InitialKeyRepeat = 15;
          KeyRepeat = 1;
          NSAutomaticCapitalizationEnabled = false;
          NSAutomaticDashSubstitutionEnabled = false;
          NSAutomaticInlinePredictionEnabled = false;
          NSAutomaticPeriodSubstitutionEnabled = false;
          NSAutomaticQuoteSubstitutionEnabled = false;
          NSAutomaticSpellingCorrectionEnabled = false;
          "com.apple.keyboard.fnState" = false;
          "com.apple.mouse.tapBehavior" = 1;
          "com.apple.sound.beep.feedback" = 0;
          "com.apple.sound.beep.volume" = 0.0;
          "com.apple.trackpad.forceClick" = true;
        };

        hitoolbox.AppleFnUsageType = "Do Nothing";

        finder = {
          _FXShowPosixPathInTitle = true;
          FXDefaultSearchScope = "SCcf";
          FXEnableExtensionChangeWarning = false;
          FXPreferredViewStyle = "clmv";
          # empties each trashed item after 30 days
          FXRemoveOldTrashItems = true;
          ShowPathbar = true;
          ShowStatusBar = true;
        };

        trackpad = {
          Clicking = true;
          TrackpadThreeFingerDrag = true;
        };

        menuExtraClock = {
          IsAnalog = false;
          Show24Hour = true;
          # always, not only when space allows
          ShowDate = 1;
          ShowDayOfWeek = true;
          ShowSeconds = true;
        };

        WindowManager = {
          EnableStandardClickToShowDesktop = false;
          EnableTiledWindowMargins = false;
          # macos's own window tiling off
          EnableTilingByEdgeDrag = false;
          EnableTilingOptionAccelerator = false;
          EnableTopTilingByEdgeDrag = false;
          GloballyEnabled = false;
          HideDesktop = true;
          StandardHideDesktopIcons = false;
          StandardHideWidgets = false;
        };
      };
    };

    # pam_tid.so got renamed to pam_tid.so.2 in macOS 27 Golden Gate
    # nix-darwin has not yet updated to support this, so we have to manually configure it here
    # security.pam.services.sudo_local.touchIdAuth = true;
    security.pam.services.sudo_local.text = ''
      auth sufficient pam_tid.so.2
    '';

    # callers: modules/eric/cli/scripts/darwin/keepawake.sh and the sketchybar sleep and battery items
    # sudoers matches arguments exactly, so a caller's pmset arguments must match a rule here verbatim
    security.sudo.extraConfig = ''
      # one approval unlocks sudo in every terminal and agent shell, since a remote session can't use touch id
      # sudo -k locks it again
      Defaults:eric timestamp_type=global
      Defaults:eric timestamp_timeout=30
      %admin ALL=(root) NOPASSWD: /usr/bin/pmset -a disablesleep 1, /usr/bin/pmset -a disablesleep 0
      %admin ALL=(root) NOPASSWD: /usr/bin/pmset -a powermode 0, /usr/bin/pmset -a powermode 1, /usr/bin/pmset -a powermode 2
    '';
  };
}
