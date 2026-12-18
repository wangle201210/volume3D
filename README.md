# volume3D

Go SDK，计算 STL、OBJ、3MF、STEP/STP 模型的几何并集体积。包名 `volume3d`，模块路径 `github.com/wangle201210/volume3D`，需要 Go 1.26+。本项目采用 GNU GPL v3 or later，许可证见根目录 `LICENSE`。

## 初始化依赖

SDK 默认使用 cgo 原生后端，严格模式下网格体积与求并均由 Manifold 计算，STEP/STP 通过 Gmsh 使用 OpenCASCADE 计算。初始化依赖后直接调用，不需要自定义构建标签：

```sh
git clone https://github.com/wangle201210/volume3D.git
cd volume3D
sh scripts/setup-native.sh
CGO_ENABLED=1 go build ./...
```

原生库下载/构建产物保存在 Git 忽略的 `vendor-sdk`、`vendor-manifold` 中，不作为仓库源码提交。初始化脚本需要 curl、tar、CMake 和 C++17 编译器。

当前实测平台为 macOS ARM64；脚本也提供 macOS x86_64、Linux x86_64 的依赖选择，后两种环境尚未实际验证。其他平台需准备对应依赖与链接配置。

CGO 和原生依赖是构建前提，SDK 没有后端开关、能力探测或纯 Go 回退。禁用 CGO 的构建不受支持。

## 在其他项目导入

当前原生依赖准备在 SDK 的源码目录中，接入方式为保留一个本地 checkout，并在调用方使用 `replace`。只执行 `go get` 不会自动准备这些原生库。

假设应用与 SDK 目录相邻，在应用的 `go.mod` 中加入：

```go
require github.com/wangle201210/volume3D v0.0.0

replace github.com/wangle201210/volume3D => ../volume3D
```

这里的 `v0.0.0` 配合本地 `replace` 使用，不表示已发布该版本。路径可以改成 SDK checkout 的实际位置。

```go
package main

import (
    "fmt"
    "log"

    "github.com/wangle201210/volume3D"
)

func main() {
    result, err := volume3d.CalculateFile("model.stl", volume3d.Options{
        Unit: volume3d.UnitMillimeter,
    })
    if err != nil {
        log.Fatal(err)
    }
    fmt.Printf("体积 %.6f cm³，尺寸 %v mm\n", result.VolumeCM3, result.DimensionsMM)
}
```

## 三种入口

```go
// 文件：默认通过扩展名识别格式。
result, err := volume3d.CalculateFile("model.3mf", volume3d.Options{})

// 内存：上传后已拿到 []byte 时直接调用。不会修改或保留 data。
result, err = volume3d.Calculate(data, volume3d.Options{
    Format: volume3d.FormatOBJ,
    Unit:   volume3d.UnitMillimeter,
})

// Reader：例如 multipart.File、文件流、bytes.Reader。SDK 不关闭调用方的 Reader。
result, err = volume3d.CalculateReader(reader, volume3d.Options{
    Format:   volume3d.FormatSTL,
    Unit:     volume3d.UnitMillimeter,
    MaxBytes: 100 << 20,
})
```

`FormatSTL`、`FormatOBJ`、`Format3MF`、`FormatSTEP`、`FormatSTP` 均可用，STP 规范化为 STEP。文件接口也可用 `Options.Format` 覆盖扩展名识别。

STL/OBJ 必须明确指定单位；支持毫米、厘米、米、英寸、英尺、微米。3MF 和 STEP/STP 按文件中的单位转换，忽略 `Options.Unit`。

默认输入大小上限为 128 MiB。`MaxBytes` 为零使用默认值，负值报错。Reader 最多额外读取一个字节以判断是否超限。

## 可选的 STEP/STP 快速计量

`FastCAD: true` 使用 OpenCASCADE 直接导入并累加每个实体的体积，重叠、重合及包含区域会重复计算。默认关闭时按布尔并集计量。两种模式均从文件读取单位并转换为毫米，不影响 `FastSTL`。

## 可选的 STL 快速计量

`FastSTL: true` 对边成对闭合、面朝向一致的单壳体计算有向体积的绝对值。仅当体积为正、有限且不超过包围盒体积（允许浮点舍入）时返回 `BackendSignedVolume`。这条路径跳过自相交检测，交叠或反向区域可能造成高估或低估。快速计算未通过时，按 `EstimateSTL` 决定是否先估算。未启用估算或估算失败时继续严格计量，最后按 `RepairSTL` 决定是否修复。SDK 默认保持严格模式，其他格式不受影响。

## 可选的 STL 局部修复

默认严格校验。传入 `Options{Unit: UnitMillimeter, RepairSTL: true}` 后，只有严格计量失败的 STL 才进入修复。SDK 在内存里处理同向重复面、退化面、少量附着的多余面、微小三角孔和局部自交，最后重新进行封闭性、朝向、自交及原生实体校验。有效模型和其他格式沿用原路径。

仅在严格计量失败后，SDK 才尝试修复原始三角面数不超过 1,000,000（含）的单壳候选。超过上限的有效模型仍可正常计量。补孔边长最多为 0.5 mm 且不超过包围盒对角线的 1%。自交处理最多迭代 12 次，最多移动 2% 的在用顶点且不超过 4096 个，每个顶点相对原位置的位移不超过 0.4 mm 和对角线的 0.4%。包围盒必须保持不变。去重后的表面积变化超过 0.2%，或局部移动前的闭合网格有向体积绝对值与最终体积相差超过最终值的 0.1%，均拒绝计量。这些阈值限制修复范围，不能保证恢复设计意图或加工公差。

成功修复时 `Result.Repaired` 为真。原文件、输入字节、哈希和源面数保持不变。修复副本仅用于计量，SDK 不保存或返回该副本。默认未启用估算时，输入过大、修复超预算或复验失败会保留原始错误，体积为零。

同时启用 `FastSTL` 和 `EstimateSTL` 时，快速计算未通过后，先对不超过 200 万面的 STL 尝试估算。按三轴分别以 512 × 512 和 421 × 421 条射线积分正绕数区间，保留空腔、重叠只算一次。将采样并集与扣除多重覆盖的有向体积比较，按后者的均值估算，计入未配对射线和积分原点漂移，全部结果最大值与最小值之比不得超过 1.01。工作量超限或分歧过大时继续严格计量。估算成功立即返回 `BackendEstimatedVolume`，不标记为修复。1% 是交叉核验门槛，无法保证与未知设计实体的误差。

`ExpectedSHA256` 可验证输入快照。3MF 直接在内存解析。CAD 后端需要临时 STEP 快照，可通过 `TempDir` 指定父目录；成功、失败及并发调用结束后都会清理 SDK 创建的目录。

## 返回值

| 字段 | 含义 |
|---|---|
| `VolumeMM3` | 立方毫米体积 |
| `VolumeCM3` | 立方厘米体积，等于 mm³ / 1000 |
| `DimensionsMM` | X、Y、Z 方向的包围尺寸；CAD 包围盒可能是保守估计，不用于推导体积 |
| `Format` | 规范化后的格式 |
| `SHA256` | 实际计算的输入快照哈希 |
| `Backend` | `BackendManifold`、`BackendSignedVolume` 或 `BackendOpenCASCADE` |
| `Triangles` / `Instances` | 网格三角形数和实例数 |
| `Solids` | CAD 严格模式为求并后实体数，快速模式为导入实体数 |
| `Notes` | 当前计算路径及几何处理说明 |

返回错误时，体积和尺寸字段为零；格式、文件名、哈希等诊断元数据可能保留。不要在 `err != nil` 时使用结果做计量。

## 错误处理

```go
if errors.Is(err, volume3d.ErrUnitRequired) {
    // STL/OBJ 缺少单位。
}
if errors.Is(err, volume3d.ErrInvalidGeometry) {
    // 不闭合、向内的 3MF 外壳、包含关系不明确等。
}
if detail, ok := errors.AsType[*volume3d.Error](err); ok {
    fmt.Println(detail.Op, detail.Format, detail.Err)
}
```

还提供 `ErrUnsupportedFormat`、`ErrInvalidOptions`、`ErrInputTooLarge`、`ErrHashMismatch`、`ErrInvalidData`。文件和 Reader 原始 I/O 错误保留在错误链中，可继续使用 `errors.Is(err, os.ErrNotExist)` 等检查。SDK 不打印日志、不退出进程。

## 并发

三个入口可并发调用，各调用使用独立输入状态。CAD 调用在 SDK 内串行执行以保护 Gmsh 的全局状态；STEP 临时文件使用独立目录。请勿在计算期间由其他 goroutine 修改传入的字节切片。

## 示例与测试

```sh
go run ./examples/basic testdata/samples/box.3mf
go test -race -count=1 ./...
go vet ./...
```

测试数据位于 `testdata`，包含闭合模型、坏模型、重叠求并、空腔、反向壳、变换和单位换算。47 项参考结果覆盖默认原生后端的数值及拒绝行为。SDK 接口测试覆盖文件/内存/Reader 一致性、大小限制、错误分类、并发和 CAD 临时文件清理。

## 范围

未覆盖全部 3MF 扩展和所有病态模型。默认严格模式下，单份 mesh 内相交/接触的壳、包含关系不明确或不支持的几何会被保守拒绝。CAD 包围尺寸可能是保守估计，不用于推导体积。

输出是模型几何体积，不包含打印填充、支撑、底座或换料废料。原生依赖许可见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 许可证

本项目采用 GNU GPL v3 or later，见根目录 [LICENSE](LICENSE)。第三方依赖许可证和测试数据来源见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
