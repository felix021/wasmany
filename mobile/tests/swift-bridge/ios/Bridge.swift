import Foundation

@_silgen_name("reportBridgeResult")
private func reportBridgeResult(_ code: Int32)

@inline(never)
private func formatValue<T: CustomStringConvertible>(_ value: T) -> String {
    return "value=\(value)"
}

private func verifyCollections(_ sample: [String]) -> Int32 {
    if sample.count != 2 || sample[0] != "bridge" || sample[1] != "Collection bridge 中文文字" {
        return 1
    }
    if ProcessInfo.processInfo.arguments.isEmpty {
        return 2
    }
    let empty = Set<NSObject>._unconditionallyBridgeFromObjectiveC(NSSet())
    if empty.first != nil {
        return 3
    }
    let number = Int32(sample.count) - 45003
    if formatValue(number) != "value=-45001" { return 12 }
    if formatValue(UInt16(65000)) != "value=65000" { return 13 }
    let manager = FileManager.default
    let directory = manager.urls(for: .documentDirectory, in: .userDomainMask)[0]
    let output = directory.appendingPathComponent("Swift 桥接 #1", isDirectory: true)
    do {
        try manager.createDirectory(at: output, withIntermediateDirectories: true)
    } catch {
        return 4
    }
    let path = output.path
    guard manager.fileExists(atPath: path) else { return 5 }
    guard let cString = path.cString(using: .utf8), cString.count > 1, cString[cString.count - 1] == 0 else {
        return 6
    }
    guard let resources = Bundle.main.resourceURL else { return 7 }
    do {
        let data = try Data(contentsOf: resources.appendingPathComponent("Info #1.bin"))
        if data.count != 31 || (data as NSData).length != 31 { return 8 }
        let empty = try Data(contentsOf: resources.appendingPathComponent("empty.bin"))
        if !empty.isEmpty { return 9 }
    } catch {
        return 10
    }
    do {
        _ = try Data(contentsOf: resources.appendingPathComponent("absent.bin"))
        return 11
    } catch {
        return 0
    }
}

@_cdecl("runSwiftCollectionBridge")
public func runSwiftCollectionBridge(_ inputs: UnsafeRawPointer) {
    let source = Unmanaged<NSArray>.fromOpaque(inputs).takeUnretainedValue()
    let sample = Array<String>._unconditionallyBridgeFromObjectiveC(source)
    DispatchQueue.main.async {
        reportBridgeResult(verifyCollections(sample))
    }
}
