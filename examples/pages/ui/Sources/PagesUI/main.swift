import AutonomatorApp

AppWindow.main([
    "today": AppPage { TodayPage(core: $0) },
    "about": AppPage { AboutPage(core: $0) },
])
