import Foundation

public enum AppInfo {
    public static var name: String { string("CFBundleName") ?? "Autonomator" }

    public static var command: String { string("AutonoCommand") ?? "autono" }

    public static var version: String { string("AutonoVersion") ?? "dev" }

    private static func string(_ key: String) -> String? {
        guard let value = Bundle.main.object(forInfoDictionaryKey: key) as? String, !value.isEmpty else { return nil }
        return value
    }
}
