import Foundation

@_silgen_name("readExecutorState")
private func readExecutorState() -> Int32

@_silgen_name("reportExecutorResult")
private func reportExecutorResult(_ code: Int32)

@_cdecl("runSwiftExecutorChecks")
public func runSwiftExecutorChecks() {
    guard Thread.isMainThread, readExecutorState() == 3 else {
        reportExecutorResult(1)
        return
    }
    guard let resource = Bundle.main.resourceURL,
          FileManager.default.fileExists(atPath: resource.appendingPathComponent("Support data #1.txt").path) else {
        reportExecutorResult(2)
        return
    }

    DispatchQueue.global().async {
        let background = !Thread.isMainThread && readExecutorState() == 0
        DispatchQueue.main.async {
            guard background, Thread.isMainThread, readExecutorState() == 3 else {
                reportExecutorResult(3)
                return
            }
            MainActor.assumeIsolated {
                reportExecutorResult(0)
            }
        }
    }
}
