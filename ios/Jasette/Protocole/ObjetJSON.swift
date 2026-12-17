import Foundation

extension Dictionary where Key == String, Value == Any {
    func chaine(_ k: String) -> String {
        switch self[k] {
        case let s as String: return s
        case let n as NSNumber: return n.stringValue
        default: return ""
        }
    }
    func entier(_ k: String) -> Int64 { (self[k] as? NSNumber)?.int64Value ?? Int64(chaine(k)) ?? 0 }
    func booleen(_ k: String) -> Bool { (self[k] as? NSNumber)?.boolValue ?? false }
    func objet(_ k: String) -> [String: Any]? { self[k] as? [String: Any] }
    func objets(_ k: String) -> [[String: Any]] { self[k] as? [[String: Any]] ?? [] }
    func chaines(_ k: String) -> [String] { (self[k] as? [Any])?.compactMap { $0 as? String } ?? [] }
}
