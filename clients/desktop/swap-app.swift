import Darwin

// Exchange two app directories atomically on the same volume.
let args = CommandLine.arguments
guard args.count == 3, renamex_np(args[1], args[2], UInt32(RENAME_SWAP)) == 0 else {
    exit(1)
}
