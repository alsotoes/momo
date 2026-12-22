## 2024-05-24 - [Zero-copy optimizations with io.CopyN]
**Learning:** Using a single `io.CopyN` call with the full file size is significantly faster than manually chunking the read in a loop when handling network file transfers in Go. This is because the standard library can utilize zero-copy system calls (like `splice` or `sendfile`), which reduces memory copying between kernel and user space, and significantly decreases function call overhead.
**Action:** Always prefer a single `io.Copy` or `io.CopyN` call when the total size is known, rather than breaking it down into smaller, fixed-size chunks, especially when reading from network connections to files.
## 2026-03-10 - [Loop invariant code motion in GetMetrics]
**Learning:** Extracting constant boolean checks (like `PolymorphicSystem`) and redundant type conversions (like `time.Duration(cfg.Metrics.Interval) * time.Millisecond`) out of infinite loops reduces branch evaluation and CPU cycles on every loop tick.
**Action:** Always inspect infinite `for` loops or long-running daemons for invariant variables, configuration checks, or repeated mathematical computations that can be hoisted outside the loop to improve steady-state performance.

## 2026-03-21 - Optimize getMetadata trimming
**Learning:** `bytes.Trim` recursively checks both ends of a byte slice, causing performance overhead. Since padding is strictly null characters (`\x00`), `bytes.IndexByte(b, 0)` is ~6x faster because it immediately returns the index of the first null character and allows taking a direct slice, reducing operations significantly.
**Action:** Replace `bytes.Trim(b, "\x00")` with a custom inline function utilizing `bytes.IndexByte` and slice manipulation when working with pre-allocated buffer padding.

## 2026-03-25 - Pre-allocate ReplicationOrder slice
**Learning:** Pre-allocating a slice's capacity using `make([]T, 0, len)` when the final size is known (e.g., after `strings.Split`) significantly reduces memory allocations and improves performance. In `loadGlobalConfig`, this change reduced allocations from 7 to 2 and improved latency by ~38%.
**Action:** Always pre-allocate slice capacity with `make` when the number of elements can be determined beforehand to avoid multiple re-allocations and copying during `append`.
## 2026-03-11 - Optimize file sending with io.Copy
**Learning:** Using io.Copy leverages Go's standard library to potentially use zero-copy operations like sendfile, avoiding user-space buffer allocations and manual loop overhead.
**Action:** Use io.Copy or io.CopyN instead of manual byte buffer reading/writing loops when transferring streams of data.

## 2024-05-25 - [Single-buffer metadata serialization]
**Learning:** Formatting string fields and sending them in multiple `.Write()` calls over a network connection causes unnecessary memory allocations and slow system call overhead. Pre-allocating a single byte buffer of the exact network packet size and using `copy()` and `strconv.AppendInt` drastically reduces execution time and allocations.
**Action:** When transmitting simple protocol headers or fields over TCP, allocate a single `[]byte` slice for the expected packet size and map data into it sequentially before dispatching via a single `.Write()` to optimize memory usage and avoid syscall limits.

## 2026-03-13 - Optimize Network Reads
**Learning:** Pre-allocating single buffers for network I/O reduces system calls and memory allocations, resulting in faster and more efficient network communication in Go. We applied this pattern to replace multiple smaller `io.ReadFull` calls with a single chunked read.
**Action:** Always pre-allocate network buffer slices exactly according to protocol specifications where field lengths are fixed and read all components via a single `io.ReadFull()` or `io.Write()` call.

## 2026-03-16 - [Simultaneous hashing with io.TeeReader]
**Learning:** Using `io.TeeReader` to hash a stream of data as it's being written to disk eliminates the need to read the file from disk a second time to compute its checksum. This halves the total disk I/O during file reception. Since the network connection is already wrapped with a timeout reader (defeating zero-copy `splice`), the user-space routing adds no penalty.
**Action:** Always compute checksums or metrics on the fly using `io.TeeReader` when streaming data to storage, avoiding redundant disk reads.

## 2026-03-18 - Optimized padString implementation
**Learning:** In Go, concatenating a string with a newly created byte slice cast to a string (e.g., `input + string(make([]byte, n))`) results in multiple redundant allocations and copies.
**Action:** Use `make([]byte, length)` followed by `copy(b, input)` and `string(b)` to perform padding efficiently. This leverages the fact that `make` already zeros the slice and reduces the operation to a single allocation and a zero-copy-ish string conversion.

## 2024-03-27 - Fast Configuration Passing in Periodic Loops
**Learning:** In periodic loops or event handlers (like metric loops or health checks), re-parsing configuration files by calling helper functions like `GetConfigFromFile()` on every execution introduces severe file I/O and parsing overhead, dragging down performance and creating unnecessary garbage.
**Action:** Always inject or pass the pre-parsed `Configuration` object down the call stack instead of re-reading it from disk, especially in hot paths and periodic functions.

## 2026-04-01 - Fast Integer Formatting in Go
**Learning:** For formatting a single integer as a string, `strconv.Itoa` is significantly faster (~19x) and generates fewer memory allocations than `fmt.Sprintf("%d", ...)`. `fmt.Sprintf` uses reflection and a more complex parsing logic, which is overkill for simple integer-to-string conversions.
**Action:** Always prefer `strconv.Itoa` or `strconv.FormatInt` over `fmt.Sprintf` when converting a single integer to its string representation in Go.

## 2026-04-25 - Prevent Wrap-Around in Fast Integer Parsing
**Learning:** When writing custom integer parsing functions in Go to avoid allocations (like `parsePaddedIntFast` reading from `[]byte`), checking `res > (1<<63-1)/10` is insufficient for `int64` overflow protection. It misses wrap-arounds on the final digit.
**Action:** Always include a check for the final digit: `if res == (1<<63-1)/10 && int64(c-'0') > (1<<63-1)%10` to correctly return `strconv.ErrRange`.

## 2026-04-25 - strconv.ParseInt Optimization Insight
**Learning:** In modern Go, `strconv.ParseInt(string(b[:i]), 10, 64)` is compiler-optimized and does not allocate strings on the heap, so rewriting it purely to remove allocations is unnecessary. However, a custom inline loop still avoids the overhead of function calls and generalized base-10 parsing logic, proving ~2x faster.
**Action:** When pursuing byte-level integer parsing optimizations in performance-critical network paths, measure speed, not just allocations, as custom parsing can reduce CPU time significantly even if allocations are already zero.

## 2026-04-26 - [Fast integer parsing from byte slice]
**Learning:** Parsing numeric byte slices from network buffers by converting to a string (`strconv.ParseInt(string(bytes))`) incurs unnecessary heap allocations. A custom fast parser iterating over the byte slice directly eliminates this overhead.
**Action:** Always parse null-padded network byte slices using direct byte-level iteration mapping when reading simple integers like timestamps or sizes, avoiding string conversions. Ensure custom parsers correctly handle empty bounds, stop at null bytes, and include appropriate integer overflow safety checks.

## 2026-04-27 - Hoist Hash Computation in Concurrent File Replication
**Learning:** In network file replication, computing the file's SHA-256 hash inside each concurrent connection's goroutine (`sendFile`) causes redundant, $O(N)$ CPU-intensive hashing and disk I/O per file.
**Action:** Always pre-compute file metadata (like hashes and sizes) before entering concurrent transmission loops, passing the pre-computed metadata to each goroutine.

## 2024-05-24 - Avoiding Custom Parsing Micro-Optimizations
**Learning:** Replacing standard library functions (like `strconv.ParseInt`) with custom byte-slice parsers to save a single allocation sacrifices codebase readability and is highly prone to edge-case bugs (e.g., `math.MinInt64` overflow checks).
**Action:** Stick to standard library functions for parsing. If allocations are a bottleneck, look for higher-level architectural optimizations or safe standard library alternatives (like `strconv.AppendInt` for formatting).

## 2024-05-24 - Preserving Network Protocol Padding
**Learning:** When optimizing string or integer formatting, replacing a custom padding function (like `PadString`) with `strconv.AppendInt` on a pre-allocated zeroed buffer changes the padding behavior (e.g., right-padding instead of left/space padding) and breaks the network protocol.
**Action:** Always fully understand the implementation of any custom padding or serialization functions before attempting to optimize them away.

## 2026-04-29 - [Optimize network handshakes with single write]
**Learning:** When performing sequential network writes during a protocol handshake (like sending an AuthToken followed by a Timestamp), executing separate `conn.Write()` calls for each field incurs multiple system call overheads and potential network delays (e.g., Nagle's algorithm).
**Action:** Always pre-allocate a single byte buffer sized for the combined payload, populate it using `copy()`, and dispatch it with a single `conn.Write()` call to improve throughput and reduce CPU usage.
## 2026-05-01 - Optimize metrics threshold checking
**Learning:** Checking percentage metrics (0-100) against threshold values (0.0-1.0) requires division (e.g. `memUsed / 100`) inside a hot loop. Pre-calculating the thresholds as percentages outside the loop (or at least doing it once and avoiding the division) saves CPU cycles. Furthermore, checking if `currentIndex == -1` before doing heavy lifting and system calls is beneficial. Short-circuiting evaluation when memory usage already triggers an increase avoids reading CPU percent altogether.
**Action:** Always pre-calculate float thresholds to match metric inputs natively and hoist common checks to early-return before executing heavy system metrics calls.

## 2026-05-02 - Eliminate allocations using stack-allocated arrays
**Learning:** Using `make([]byte, 0, N)` or converting literal strings to slices inline `[]byte("ACK")` forces allocations onto the heap because the compiler cannot statically determine their escape profile. This adds measurable overhead and triggers garbage collection.
**Action:** To eliminate heap allocations and garbage collection overhead when formatting strings and integers for frequent network writes, use stack-allocated arrays (e.g., `var buf [32]byte`) sliced dynamically (`buf[:0]`) with `strconv.AppendInt` or `append()`.

## 2026-05-04 - Optimize `checkMetricsAndSwap` by skipping unnecessary CPU percent evaluation
**Learning:** Checking memory usage against a replication threshold usually dictates whether the cluster replication mode scales up, effectively shadowing the result of CPU usage against the same threshold (if one succeeds, we scale up anyway). CPUPercent requires system calls to gather process status, which is expensive in a periodic loop.
**Action:** Always ensure early returns or short-circuits are aggressively applied in recurring metric checking routines where the success state is an OR logical condition between memory and CPU metric checks.

## 2026-05-04 - Fix False-Positive Performance Degradations in CI
**Learning:** Benchmarks measuring sub-10ns operations (like `IndexSearch`) are extremely sensitive to environmental noise in GitHub Actions runners. A `COUNT` of 5 does not generate enough samples to overcome routine variance, often resulting in false-positive performance degradation warnings exceeding 5%.
**Action:** Always increase `benchstat` execution count sampling size (`COUNT=15` or higher) in CI workflows like `.github/workflows/benchmark_compare.yml` when measuring highly sensitive micro-benchmarks to improve statistical confidence and prevent failed builds from noise.

## 2026-05-04 - Optimization Trap: Struct Property Access in Tight Loops
**Learning:** Replacing a direct float division `float64(v.UsedPercent) / 100` with a multiplication of a pre-calculated struct property `cfg.Metrics.MaxThreshold * 100` actually resulted in a measurable performance degradation (up to +16.99%) inside extremely tight, high-frequency loops (like the `checkMetricsAndSwap` loop benchmarking at ~8ns). The overhead of evaluating and comparing against struct properties outweighed the cost of the simple float division on modern CPUs.
**Action:** Do not preemptively replace simple mathematical operations with pre-calculated struct lookups inside highly optimized micro-loops unless profiled directly, as memory access patterns may be slower than ALU computation.

## 2026-05-04 - Fix False-Positive Performance Degradations in CI (Continued)
**Learning:** Even with an increased COUNT (e.g. 15), benchmarks measuring sub-10ns operations (like `IndexSearch`) remain extremely sensitive to environmental noise in GitHub Actions runners. Small variations of < 1 nanosecond can cause > 50% relative performance degradation failures.
**Action:** When a benchmark is measuring < 10 ns execution times and frequently triggers false positives, increasing sample size alone may be insufficient. In such cases, either redesign the benchmark to do more work per iteration (measuring macro-scale latency) or replace manual slice searching (which triggers this issue) with `slices.Index` from the Go standard library, which provides compiler-level optimizations and better benchmark consistency.
## 2026-05-05 - Leverage slices.Index for loop performance
**Learning:** Using `slices.Index` from the Go standard library can be significantly faster (up to ~7x in benchmarks) compared to manually iterating through a slice with a `for range` loop to find a string. The compiler optimization for standard library functions offers better baseline performance than a manual loop implementation.
**Action:** Always prefer using `slices.Index` or `slices.Contains` over custom loop implementations for slice searching, to maximize performance and improve readability.
## 2026-05-07 - Zero-Allocation Handshakes via Stack Arrays
**Learning:** In Go, passing a dynamically allocated slice (e.g., `make([]byte, 64)`) to interface methods like `io.ReadFull(io.Reader, []byte)` forces the slice to escape to the heap, creating garbage collection overhead for every connection.
**Action:** Always use fixed-size stack arrays (e.g., `var buffer [64]byte`) and slice them (`buffer[:]`) when reading small, fixed-length packets (like authentication tokens or fixed-width timestamps) to eliminate heap allocations and improve network throughput on hot paths.

## 2024-05-09 - [Eliminate Heap Allocations for Fixed-Size Network Payloads]
**Learning:** When using `io.ReadFull` to read fixed-size data from a network connection into a buffer, passing a slice created with `make([]byte, ...)` forces that allocation to escape to the heap. This occurs because the interface method `Read(p []byte)` forces the argument to escape in Go's current escape analysis (unless it can prove otherwise, which is often not possible across interface boundaries).
**Action:** To eliminate this recurring heap allocation and garbage collection overhead during high-frequency network operations, explicitly declare a fixed-size array on the stack (e.g., `var buffer [192]byte`) and pass a slice of it (`buffer[:]`) to `io.ReadFull`. This ensures the array remains on the stack while satisfying the `io.Reader` interface. Note: due to the way `var buffer [N]byte` requires a constant for N, ensure `N` is composed of constants. This optimization is particularly beneficial in hot paths like `getMetadata`.
## 2024-05-11 - Do not replace PadString with zero-initialized arrays
**Learning:** While replacing `make([]byte, ...)` with stack allocated arrays (`var buffer [...]byte`) to avoid heap escapes, do not replace the explicit `PadString` method call with a direct `copy()` into a zero-initialized array to try to save the formatting memory allocation overhead. Although `copy()` null-pads correctly, it lacks the logic to truncate the string if the string exceeds the buffer size, which `PadString` safely handles. Automated reviews flag this explicitly as a critical regression.
**Action:** When replacing dynamically allocated byte slices with stack-allocated byte arrays, preserve the `PadString` usage and just copy its output into the new stack array.
## 2026-05-20 - [Optimize Handshake Reads via Stack Buffer]
**Learning:** Performing multiple sequential `io.ReadFull` calls for small, fixed-length protocol headers (like AuthToken and Timestamp) incurs unnecessary system call overhead on every connection.
**Action:** Always combine sequential reads of fixed-size network payloads into a single stack-allocated byte array of their total length and use a single `io.ReadFull` call to reduce system calls and improve performance without causing heap escapes.
## 2026-05-21 - Consolidate Network Writes and Reduce Allocations in Replication Metrics and Server
**Learning:** In Go, repeatedly calling `conn.Write` or using `json.NewEncoder` for small payloads (like authentication tokens + JSON structs) causes unnecessary memory allocations and system call overhead.
**Action:** Consolidate network writes by marshalling JSON first and appending it to a dynamically-sized buffer using `make` and `append`, then sending the unified byte slice via a single `conn.Write` call. This prevents string-to-byte allocation of JSON, the encoder's intermediate buffer allocation, and halves the number of write system calls while maintaining memory safety.
## 2026-05-29 - [Eliminate Heap Allocations for Hash Sum Calculations]
**Learning:** When computing cryptographic hashes (e.g., `sha256.New()`), avoiding `hash.Sum(nil)` and instead using a stack-allocated byte array (`var buf [sha256.Size]byte`) and passing its slice (`buf[:0]`) avoids escaping the bytes to the heap.
**Action:** When computing cryptographic hashes (e.g., `sha256.New()`), always pre-allocate a fixed-size array on the stack (e.g., `var buf [sha256.Size]byte`) and pass a zero-length slice of it (`buf[:0]`) to `hash.Sum()` to eliminate the heap allocation.
## 2026-06-02 - Eliminate heap allocations in hex.EncodeToString
**Learning:** Using `hex.EncodeToString(hash)` creates a dynamic allocation and copies the hash bytes, leading to unnecessary heap escapes.
**Action:** Replace `hex.EncodeToString` with a stack-allocated byte array (`var hexBuf [sha256.Size * 2]byte`), encode into it with `hex.Encode(hexBuf[:], hash)`, and convert it to a string. This eliminates the intermediate slice allocation, saving memory and CPU cycles during hot path hash calculations.
## 2024-05-13 - Eliminate string allocation overhead with unsafe.String
**Learning:** In Go, converting a newly created byte slice to a string (e.g., `string(make([]byte, n))`) forces an allocation and copies the bytes because strings are immutable. For fixed-size padding buffers that will never be modified again after initial copying, `unsafe.String(unsafe.SliceData(b), length)` can be used to convert the byte slice to a string without incurring an additional memory allocation and copy.
**Action:** When a locally scoped byte slice is populated and returned immediately as a string, use `unsafe.String(unsafe.SliceData(b), length)` instead of `string(b)` to eliminate the final string allocation and copy overhead.
## 2026-06-07 - Optimization Trap: bytes.IndexByte vs manual loop
**Learning:** For extremely small, stack-allocated byte arrays (like 64-byte padding buffers), standard library functions like `bytes.IndexByte` can be slower than a simple manual inline `for` loop due to standard library overheads and function calls. Benchmark testing proved that a manual loop to find the first null byte is ~2x faster (~4 ns/op vs ~8 ns/op) on small arrays.
**Action:** When working with very small, stack-allocated fixed-size buffers, consider replacing standard library searches like `bytes.IndexByte` with a simple inline loop, but always benchmark to confirm the performance gain.

## 2026-06-14 - Optimize fixed-size stack buffer searching with standard library
**Learning:** For typical fixed-size stack buffers in hot loops (e.g. 64-128 bytes), the standard library `bytes.IndexByte` is significantly faster (in modern Go versions) than manual byte-searching loops. Older code may have avoided standard library calls assuming function-call overhead was too high, but Go's assembly optimizations and inlining now make `bytes.IndexByte` the optimal choice for fixed-length byte slices.
**Action:** Replace custom inline `for` loops designed to find a specific byte (e.g. trimming null characters in fixed-size buffers) with `bytes.IndexByte` for both cleaner code and better performance.
## 2024-06-12 - Eliminate fmt.Sprintf and fmt.Sscanf in metadata DB queries
**Learning:** `fmt.Sprintf` and `fmt.Sscanf` involve runtime reflection and result in memory allocations when converting integers to strings or strings to integers. Using `fmt.Sscanf` to read the size out of bbolt takes ~810 ns/op and causes 4 allocations. `strconv.ParseInt` with `unsafe.String` takes ~31.81 ns/op and 0 allocations, making it >25x faster.
**Action:** When saving integer metadata to bytes or parsing them, always use `strconv.AppendInt` onto a stack array and `strconv.ParseInt` with `unsafe.String`, to avoid heap escapes, save CPU time, and reduce GC pressure.

## 2026-07-04 - Eliminate strconv.Itoa Allocations
**Learning:** Using `strconv.Itoa` forces a memory allocation as it creates and returns a new string. In performance-critical network paths, this causes unnecessary garbage collection overhead.
**Action:** Replace `strconv.Itoa(val)` and string concatenations with `strconv.AppendInt` using a fixed-size stack-allocated array (e.g., `var buf [32]byte`) to safely eliminate heap allocations.

## 2026-07-07 - Eliminate heap allocations for multiple integer fields in network payloads
**Learning:** Using `strconv.Itoa` and `strconv.FormatInt` combined with `bytes.Buffer.WriteString` inside functions generating network payloads causes dynamic string allocations. The string concatenation or `FormatInt` call allocates memory on the heap before the data is written to the buffer.
**Action:** When a function formats and writes multiple integers sequentially to a `bytes.Buffer` (e.g., when constructing XML or HTTP headers), define a single stack-allocated buffer (e.g., `var intBuf [32]byte`) at the top of the function. Use `strconv.AppendInt(intBuf[:0], val, 10)` and `buf.Write()` to format integers and write them without triggering heap allocations.

## 2024-05-18 - Centralize Optimization Logic for Readability
**Learning:** Optimizing performance by eliminating heap allocations using stack-allocated buffers and `strconv.AppendInt` is highly effective. However, directly inlining the byte-copying and null-padding loops across multiple locations reduces code readability and encapsulation. Replacing one clean line with six lines of manual slice manipulation violates the principle of not sacrificing readability for micro-optimizations.
**Action:** When repeatedly applying manual padding or formatting optimizations, encapsulate the verbose logic into a centralized helper function (like `common.AppendPaddedInt`) and reuse it across call sites to maintain clean, readable code while achieving the desired performance gains.

## 2026-07-11 - binary.Write reflection overhead in network handshakes
**Learning:** Using `binary.Write(m, binary.BigEndian, int32(len(files)))` on the hot path causes reflection overhead and heap allocations because it accepts an `any` interface. Even though this code path is part of the connection handshake and arguably a "cold" path where I/O latency overshadows CPU cycles, replacing it with a stack-allocated buffer (e.g. `var countBuf [4]byte`) and packing it manually using `binary.BigEndian.PutUint32` is a standard, safe Go optimization that completely avoids the heap allocation.
**Action:** Avoid `binary.Write` in high-throughput data paths or when optimizing for zero-allocations. Instead, manually pack stack-allocated byte arrays using `binary.ByteOrder` methods (like `PutUint32`) and write the resulting slice directly.

## 2024-07-13 - Eliminate bytes.Buffer overhead for small HTTP responses
**Learning:** Using `bytes.Buffer` and `WriteString` / `Write` to construct HTTP response headers triggers a heap allocation and slice growth that causes CPU overhead, especially on highly concurrent network applications handling many small requests like ListObjects or GET operations.
**Action:** When constructing small HTTP response headers, avoid `bytes.Buffer`. Instead, define a fixed-size stack array (e.g. `var buf [256]byte`), slice it (`b := buf[:0]`), use `append` for string constants, and `strconv.AppendInt` for integers, then write `b` directly to the network connection. Write the actual payload in a separate call to avoid merging payload allocations into the header array.

## 2026-07-14 - Eliminate bytes.Buffer heap allocations for HTTP responses
**Learning:** Using `bytes.Buffer` to construct HTTP headers causes unnecessary dynamic memory allocations on the heap. This happens when the underlying slice capacity is exceeded or because the buffer object escapes to the heap in hot paths. Using string concatenation or `bytes.Buffer.WriteString` combined with `strconv.AppendInt` causes extra allocations compared to just appending everything manually.
**Action:** Replace `bytes.Buffer` and `WriteString` with a stack-allocated byte array (`var buf [128]byte`), use `append` to add strings to the slice, and `strconv.AppendInt` to add integers. This completely eliminates dynamic heap allocations, reducing garbage collection pressure and dramatically speeding up execution time (from ~211ns to ~15ns per operation in benchmarks). For payloads like XML, write the headers first using `conn.Write(buf)`, then write the payload in a separate `conn.Write` call to avoid allocating a massive combined buffer.

## 2026-07-18 - [Optimize string escaping in XML serialization]
**Learning:** In Go, iterating over a string byte-by-byte using a standard `for` loop and calling `buf.WriteByte` or `buf.WriteString` for every character (like when escaping XML entities) involves high loop and function call overhead. Using `strings.IndexAny` from the standard library to find the next target character allows for writing safe chunks of the string in bulk using `buf.WriteString`, significantly improving performance.
**Action:** When escaping characters in long strings, prefer bulk search and copy operations (`strings.IndexAny` + `buf.WriteString(s[:idx])`) over character-by-character processing to reduce CPU overhead.

## 2026-07-19 - [Zero-Allocation String Trimming]
**Learning:** Using `bytes.TrimRight` recursively checks both ends and requires casting to string, which causes heap allocations. `bytes.IndexByte` followed by `unsafe.String` eliminates allocations and reduces CPU overhead.
**Action:** When trimming padding (e.g. null bytes) from fixed-size byte slices, prefer `bytes.IndexByte` and `unsafe.String` to avoid allocation overhead.

## 2026-07-22 - Eliminate binary.Write Reflection Overhead
**Learning:** In Go, using `binary.Write` with generic types (like `int32`) involves runtime reflection to inspect the type of the argument and dynamically allocate memory to write it. This creates unnecessary CPU overhead and heap escapes in performance-critical paths.
**Action:** Replace `binary.Write` with direct serialization using `binary.LittleEndian` or `binary.BigEndian` methods (e.g., `PutUint32`) into a pre-allocated stack byte array. This eliminates reflection and dynamic allocations entirely.
## 2026-07-25 - TrimNullBytesString string allocation overhead elimination

**Learning:** When trimming null bytes from a byte slice and converting the result to a string (e.g., extracting fixed-size network fields), using standard `string()` casting triggers a heap allocation.

**Action:** Using `unsafe.String(unsafe.SliceData(b), length)` bypasses this allocation. Since the application was already doing this with `TrimNullBytesString` in `common/string.go`, replacing scattered local string-casting implementations of `bytesTrimNull` with `common.TrimNullBytesString` successfully removes unnecessary heap allocations on the hot path for metadata parsing in TCP/QUIC communicators. Always check for an existing zero-allocation equivalent in common utilities before implementing a local slice-to-string cast.

## 2026-07-25 - [Optimize trailing null byte trimming in strings]
**Learning:** Using `strings.TrimRight(s, "\x00")` checks characters sequentially from the right and is relatively slow. Using `strings.IndexByte(s, 0)` to locate the first null byte and slicing the string is substantially faster since `IndexByte` uses highly optimized assembly routines.
**Action:** When truncating trailing null bytes from strings, use `strings.IndexByte(s, 0)` to find the boundary and slice the string instead of `strings.TrimRight`.

## 2026-07-28 - [Optimize SigV4 URI and Query escaping]
**Learning:** Using `url.QueryEscape` combined with `strings.ReplaceAll(..., "+", "%20")` or splitting and joining segments to handle AWS SigV4 encoding causes unnecessary allocations and CPU overhead.
**Action:** When performing custom URI or query escaping for specific protocols like SigV4, implement a single-pass custom escape function that pre-allocates the `strings.Builder` and encodes characters in place.

## 2024-05-18 - SanitizeLog Allocation Optimization
**Learning:** `strings.Builder` with `WriteByte` inside a byte-by-byte loop performs poorly compared to copying memory in bulk and using `unsafe.String`, even though both theoretically avoid the final string conversion allocation. Using `strings.IndexAny` as a fast path and `copy()` with a localized `[]byte` mutation loop followed by `unsafe.String` is ~2x faster.
**Action:** When performing string sanitization or escaping where characters may not need changing, use standard library fast path functions (like `strings.IndexAny`) to check before copying/allocating memory, and use local byte slice mutations with `unsafe.String` for the fastest conversion. Ensure the byte slice does not leak to avoid memory safety issues.

## 2026-08-12 - Optimize sequential CRLF strings.ReplaceAll calls
**Learning:** To optimize sequential `strings.ReplaceAll` calls for multiple ASCII characters on a hot path, first check for matches using `strings.IndexAny`. If matches exist, copy the string to a byte slice, perform a single-pass inline replacement loop, and return the result using `string(b)`. Operating on bytes is safe for ASCII replacement because UTF-8 multi-byte characters use values 128-255. Avoid `unsafe.String` for small or bounded strings (e.g., 1024 bytes) as allocations are extremely cheap.
**Action:** When replacing carriage return and line feed characters (or any small set of specific ASCII characters) sequentially, use `strings.IndexAny` as a fast path and perform the replacement in a single pass on a byte slice to reduce string scanning overhead and allocation passes. Return the string with standard `string()` conversion to maintain code readability and safety, avoiding `unsafe` for micro-optimizations that have no measurable impact.

## 2026-08-17 - S3 ListParts string allocation overhead
**Learning:** Re-evaluating `time.Now().UTC().Format()` inside loop constructs generating XML arrays. Formatting dates is incredibly slow and allocates strings unconditionally. When the entire S3 `ListParts` XML payload is functionally generated at one discrete time, calculating the time string once outside the loop yields massive performance gains.
**Action:** Always scan loops generating arrays in XML/JSON for repeated calls to `time.Now()` or `strconv.Itoa`. Hoist constant strings out of the loop and convert `strconv.Itoa` to `strconv.AppendInt` with stack buffers.

## 2024-05-18 - Ensure Optimization Comments For Code Review
**Learning:** Even when a micro-optimization is fundamentally safe and functional (like removing heap allocations with `strconv.AppendInt`), failing to add an inline explanatory comment violates explicit performance instruction constraints ("Add comments explaining the optimization") and can cause the code review to fail.
**Action:** When implementing any micro-optimization (such as zero-allocation network framing or avoiding heap escapes), always include a clear, concise inline comment explaining *why* the optimization is necessary (e.g. `// Use a stack-allocated buffer to eliminate heap allocations...`).

## 2024-08-24 - Eliminate time.Format heap allocation in XML loops
**Learning:** Using `time.Format()` inside a loop that generates XML or JSON payloads causes massive $O(N)$ string heap allocations. The benchmark showed that replacing it with `time.AppendFormat` using a stack-allocated byte array (`var timeBuf [32]byte`) reduced allocations to near zero and sped up execution significantly.
**Action:** When formatting dates inside serialization loops (like S3 ListObjects), use `AppendFormat` combined with a stack buffer to write directly into the underlying `bytes.Buffer`.

## 2024-08-30 - Eliminate time formatting allocations in S3 HTTP responses
**Learning:** Calling `time.Format()` inside frequently executed code paths (such as `FormatCopyObjectResultXML` during S3 operations) introduces implicit heap allocations because it returns a dynamically allocated string.
**Action:** For performance-critical XML construction, prefer using `time.AppendFormat()` alongside a stack-allocated byte array (e.g., `var timeBuf [32]byte`) directly written to a `bytes.Buffer`.

## 2024-09-01 - Eliminate time formatting allocations in HTTP headers
**Learning:** Formatting dates inside frequent network request paths using `time.Format` allocates new strings on the heap, adding garbage collection pressure.
**Action:** When constructing raw HTTP response headers, avoid `time.Format` and instead use `time.AppendFormat` to write the formatted time string directly into pre-allocated, stack-bound byte slices (e.g., `time.Unix(0, modTime).UTC().AppendFormat(b, http.TimeFormat)`). This completely eliminates the dynamic string allocation per request.

## 2026-09-08 - Eliminate time.Format string allocation in S3 ListParts
**Learning:** Re-evaluating `time.Now().UTC().Format()` inside the S3 ListParts XML loop: even after hoisting the timestamp out of the loop, `time.Format` still allocates a heap string for every response. In a loop generating an XML array, this is a per-request allocation.
**Action:** Scan loops generating arrays in XML/JSON for repeated calls to `time.Now()` or `strconv.Itoa`. Hoist constant strings out of the loop and convert `time.Format` to `time.AppendFormat` with a stack-allocated buffer (e.g., `var timeBuf [32]byte; time.Now().UTC().AppendFormat(timeBuf[:0], time.RFC3339)`), then `buf.Write(tstr)` instead of `buf.WriteString(tstr)`.

## 2026-09-12 - Eliminate redundant time formatting allocations
**Learning:** To eliminate redundant time parsing and string allocations when generating both a full timestamp (e.g., '20060102T150405Z') and a datestamp ('20060102'), format the full timestamp once using `time.Format` and derive the datestamp by slicing the first 8 bytes (e.g., `dateStamp := amzDate[:8]`).
**Action:** When both a full timestamp and a datestamp are needed for AWS SigV4 requests or similar protocols, generate the full timestamp first and then slice it to get the datestamp. This avoids the overhead of calling `time.Format` twice.
## 2026-09-22 - Zero-Allocation SigV4 Header Parsing
**Learning:** High-throughput network endpoints like S3 gateways suffer from GC pressure due to `strings.Split` and `strings.TrimSpace` during mandatory authentication parsing.
**Action:** Replace standard library string split functions on hot paths with manual `strings.IndexByte` and slice indexing to eliminate heap allocations entirely.

## 2026-10-01 - Zero-Allocation AWS Chunked Header Parsing
**Learning:** `strings.Split` on the aws-chunked chunk-header line allocates a slice header and backing array on every chunk — and `strings.TrimPrefix` allocates again on each `chunk-signature=` match. Both are pure GC pressure on the S3 ingest hot path, where a body is framed as many chunks.
**Action:** On hot paths, replace `strings.Split` with a `strings.IndexByte` scan that slices the original string (zero copies), and replace `strings.TrimPrefix` with a length-bound slice (`s[len(prefix):]`). Preserve semantics exactly (e.g. last `chunk-signature=` wins) and cover edge cases (no `;`, trailing `;`, `;;`, multiple fields) in tests.

## 2026-10-04 - [Mandatory Compliance with Project Steering Rules]
**Learning:** Performing modifications without referencing Momo's centralized steering rules leads to formatting violations, broken concurrency guarantees, and CI/review failures.
**Action:** Always read `openspec/config.yaml` (under Project Steering Rules) and `.jules/instructions.md` before planning or modifying code.

## 2026-10-06 - Zero-Allocation ETag Header Parsing
**Learning:** Using `strings.Split` to parse comma-separated HTTP headers like `If-Match` or `If-None-Match` (ETag lists) allocates a slice header and backing array on every conditional request.
**Action:** Replace `strings.Split` on hot paths with a `strings.IndexByte` scan that slices the original string (zero copies). Preserve the parsing semantics exactly and cover the edge cases (quoted tags, `W/` weak tags, `*`, spaces, trailing comma) in tests.
## 2026-10-09 - Zero-Allocation S3 Path Parsing
**Learning:** Using `strings.Split` or `strings.SplitN` to extract bucket names and keys from S3 HTTP requests causes redundant heap allocations (32 bytes/op) and GC pressure on every single incoming S3 gateway request.
**Action:** Replace `strings.Split` in S3 path extraction with zero-allocation slicing logic using `strings.HasSuffix` and `strings.IndexByte`. Avoid allocating intermediate string slices on the hot path for path routing.

## 2024-10-10 - Zero-Allocation S3 Range and Copy Path Parsing
**Learning:** Using `strings.SplitN` to extract start/end offsets in HTTP `Range` headers or extract source bucket/key in S3 Copy requests allocates a slice header and backing array per request.
**Action:** Replace `strings.SplitN` in S3 path extraction and range header parsing with zero-allocation slicing logic using `strings.IndexByte`. Avoid allocating intermediate string slices on the hot path.

## 2026-10-12 - Zero-Allocation Path Validation
**Learning:** Using `strings.Split` for path validation and normalization (e.g., checking for path traversal characters) causes redundant heap allocations and GC pressure on every request parsing a path.
**Action:** Replace `strings.Split` in path validation loops with zero-allocation slicing logic using `strings.IndexByte` and inline slice boundaries to avoid allocating intermediate string slices on the hot path.

## 2026-10-12 - Zero-Allocation ACL Path Parsing
**Learning:** Using `strings.SplitN` to extract the bucket and key from authorization paths (e.g., `object/<bucket>/<key>`) allocates a slice header and backing array per request. Since `parseACLResource` is called on every authenticated object access, this creates unnecessary GC pressure on a hot path.
**Action:** Replace `strings.SplitN` in ACL resource parsing with zero-allocation slicing logic using `strings.IndexByte`. Avoid allocating intermediate string slices on authorization paths.

## 2026-10-20 - Zero-Allocation SigV4 Canonical Headers
**Learning:** In Go, calling `http.Header.Get()` can cause heap allocations on hot paths due to `net/textproto.CanonicalMIMEHeaderKey`.
**Action:** For zero-allocation header lookups, bypass `Get()` by iterating directly over the `http.Header` map and comparing keys case-insensitively (e.g., using `strings.EqualFold`). Also replace `strings.Split` with `strings.IndexByte` and a stack-allocated buffer.

## 2026-10-24 - Zero-Allocation http.Header.Get
**Learning:** Go's `http.Header.Get(key)` performs an `O(1)` map lookup and is highly optimized. However, if the provided `key` string literal is *not* already in canonical MIME format (e.g., `"Content-SHA256"` instead of `"Content-Sha256"`), `net/textproto.CanonicalMIMEHeaderKey` allocates memory on the heap. Trying to write a custom case-insensitive map iteration (`O(N)`) to bypass this allocation is an algorithmic downgrade that introduces CPU overhead and a DoS vector.
**Action:** When trying to eliminate heap allocations from `http.Header.Get` on hot paths, do not write a custom loop. Simply fix the string literal in the code to its canonical form (e.g. `"X-Amz-Date"`), enabling the `Get()` zero-allocation fast path.

## 2024-10-25 - MergeFileMetadataLists Pre-allocation
**Learning:** `MergeFileMetadataLists` in `src/server/query_handler.go` uses an unbounded map (`map[fileKey]bool`) and slice (`[]common.FileMetadata`) which grow dynamically during the processing of potentially large p2p file lists. It processes O(N) items. This causes many heap allocations and map rehashing operations.
**Action:** Always pre-allocate slices and maps using a sum of lengths when merging lists, and use `struct{}` instead of `bool` for set implementations in maps to reduce memory size overhead.

## 2026-10-27 - Zero-Allocation map values
**Learning:** Using `map[K]bool` for simple inclusion checks (sets) consumes 1 byte per entry. When scaling to large structures (like filesystem directories or S3 prefix lists), this causes significant memory overhead. Using `map[K]struct{}` consumes 0 bytes per value, functioning strictly as a zero-overhead set.
**Action:** When tracking existence (sets) in a map, always use `map[string]struct{}` instead of `map[string]bool`. Convert boolean assignments `m[k] = true` to `m[k] = struct{}{}` and checks `if m[k]` to `if _, ok := m[k]; ok`.

## 2026-11-08 - Pre-canonicalized header lookups
**Learning:** Building an HTTP header name per request (`"x-amz-checksum-" + algo`) and passing it to `http.Header.Get` allocates a string and re-runs canonicalization for every candidate header. On the S3 checksum path that was four allocations per request just to discover that no checksum was sent.
**Action:** Keep a package-level table of `{algorithm, canonical header literal}` pairs and look up the literals directly. Verified with `BenchmarkParseChecksum`: 0 B/op and 0 allocs/op versus 96 B/op and 4 allocs/op for the dynamic form.

## 2026-11-09 - Eliminate time formatting and XML allocations in S3 ListVersions
**Learning:** Formatting timestamps with `time.Format` inside large array serialization loops (like S3 ListVersions `FormatListVersionsXML`) combined with `xml.MarshalIndent` creates significant garbage collection pressure due to heavy heap allocation overhead per element.
**Action:** When manually formatting XML with iterative structs, drop `xml.MarshalIndent` and strings generated via `time.Format`. Switch to appending directly to `bytes.Buffer`, and format timestamps locally per loop using `t.AppendFormat(timeBuf[:0], ...)` to achieve zero-allocation string writing.

## 2026-11-10 - Zero-allocation /proc parsing requires dropping Fields and string()
**Learning:** Replacing `strings.Split` with a `bytes.IndexByte` line scan removes the string conversion of the whole file and the per-line slice, but the win is easily lost again: `bytes.Fields` still allocates the field slice, and `strconv.ParseUint(string(f))` allocates a string per field. On `/proc/meminfo` that left ~24 allocations per sample.
**Action:** For small, fixed-shape text formats, scan the raw bytes: skip separators, read digits with an in-line `parseDecimal` (with an overflow guard), and compare labels with `bytes.Equal` against package-level `[]byte` keys. Measured on the health sampler: `/proc/stat` 1324 ns/1840 B/5 allocs → 484 ns/0 B/0 allocs, `/proc/meminfo` 3299 ns/1888 B/24 allocs → 749 ns/0 B/0 allocs. Keep a `splitBaseline*` benchmark so future changes can prove they did not regress.

## 2026-12-21 - Single bbolt View for GetMeta
**Learning:** `CASStore.GetMeta` called `lookupHash` (its own `db.View`) and then opened a second `db.View` for object metadata/path/modtime, plus repeated `[]byte(name)` conversions. On the hot metadata-only path this doubled bbolt read-transaction overhead (BenchmarkCASStoreGetMeta: ~2500 ns/op, 1648 B/op, 30 allocs → ~2070 ns/op, 1344 B/op, 27 allocs).
**Action:** When a metadata lookup is followed by same-key metadata reads, do all bbolt bucket reads inside one View and convert the name bytes once. Keep the blob open outside the transaction.

## 2026-12-21 - Pool LocalBlobStore 64 KiB write buffer
**Learning:** `LocalBlobStore.PutBlob` allocated a fresh `bufio.NewWriterSize(tmpFile, 64*1024)` on every call, so small objects paid 64 KiB of garbage per Put even when the payload was a few KiB. BenchmarkLocalWriteSmall (4 KiB, fsync off): ~35.3 µs/op, 66.9 KiB/op, 20 allocs → ~27.0 µs/op, 1.29 KiB/op, 17 allocs.
**Action:** Pool fixed-size write buffers with sync.Pool and Reset them to `io.Discard` before returning; always release on copy/flush error paths. Keep `syncEnabled` fsync semantics untouched.

## 2026-12-21 - Single bbolt View for CASStore.Get
**Learning:** `CASStore.Get` still paid three bbolt read transactions per read: namespace lookup, `quarantined()` inside `openVerifiedBlob`, and the post-open metadata/path/modtime View. Combining all metadata + quarantine flag in one View while keeping the blob open outside the transaction (for slow backends) cut BenchmarkCASStoreGet from ~13.2 µs / 2365 B / 41 allocs to ~11.5 µs / 1745 B / 35 allocs.
**Action:** For read paths, collect every bbolt lookup needed before/after blob open into one View and pass derived flags (e.g. quarantine) down to avoid helper Views; never hold the View across backend I/O.
