import Foundation

@_silgen_name("verifySwiftRequest")
private func verifySwiftRequest(_ request: UnsafeRawPointer, _ policy: UInt, _ timeout: Double) -> Int32

@_silgen_name("mutateSourceRequest")
private func mutateSourceRequest(_ request: UnsafeRawPointer)

@_silgen_name("loadSwiftRequest")
private func loadSwiftRequest(_ request: UnsafeRawPointer)

@_cdecl("runSwiftRequest")
public func runSwiftRequest(_ resource: UnsafeRawPointer, _ source: UnsafeRawPointer) -> Int32 {
    let file = URL._unconditionallyBridgeFromObjectiveC(
        Unmanaged<NSURL>.fromOpaque(resource).takeUnretainedValue()
    )
    let original = URLRequest(url: file, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 17.5)
    var edited = original
    edited.timeoutInterval = 31.25
    guard edited.timeoutInterval == 31.25, edited.cachePolicy.rawValue == 1 else { return 1 }
    guard let path = original.url?.path,
          path.hasSuffix("bridge space %20 # 中文.html"),
          path.hasSuffix(""),
          !path.hasSuffix("BRIDGE SPACE %20 # 中文.HTML"),
          !path.hasSuffix(".htm") else { return 2 }

    let first = original._bridgeToObjectiveC()
    let second = edited._bridgeToObjectiveC()
    guard verifySwiftRequest(UnsafeRawPointer(Unmanaged.passUnretained(first).toOpaque()), 1, 17.5) == 1,
          verifySwiftRequest(UnsafeRawPointer(Unmanaged.passUnretained(second).toOpaque()), 1, 31.25) == 1 else {
        return 3
    }

    let mutable = Unmanaged<NSURLRequest>.fromOpaque(source).takeUnretainedValue()
    let snapshot = URLRequest._unconditionallyBridgeFromObjectiveC(mutable)
    mutateSourceRequest(source)
    guard let restoredPath = snapshot.url?.path,
          restoredPath.hasSuffix("bridge space %20 # 中文.html"),
          snapshot.timeoutInterval == 45.5,
          snapshot.cachePolicy.rawValue == 2 else { return 4 }
    if case .some = URLRequest._unconditionallyBridgeFromObjectiveC(mutable).url { return 5 }

    let restored = snapshot._bridgeToObjectiveC()
    guard verifySwiftRequest(UnsafeRawPointer(Unmanaged.passUnretained(restored).toOpaque()), 2, 45.5) == 1 else {
        return 6
    }
    loadSwiftRequest(UnsafeRawPointer(Unmanaged.passUnretained(first).toOpaque()))
    return 0
}
