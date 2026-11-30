# 原生依赖与测试数据来源

- Manifold 3.3.2：Apache-2.0，完整文本见 [`licenses/Manifold-Apache-2.0.txt`](licenses/Manifold-Apache-2.0.txt)，上游版本见[该版本仓库](https://github.com/elalish/manifold/tree/v3.3.2)。
- Gmsh 4.15.2：GPL-2.0-or-later，附上游列出的组合例外，完整文本见 [`licenses/Gmsh-LICENSE.txt`](licenses/Gmsh-LICENSE.txt)，官方说明见[Gmsh 分发条件](https://gmsh.info/doc/texinfo/#Copying-conditions)。Gmsh SDK 内集成的其他组件还应遵守其各自许可。

SDK 默认链接原生依赖，要求启用 CGO。初始化脚本从官方地址下载，下载及编译产物不加入 Git。分发原生库或包含这些库的产物时，仍需按上游许可随附相应许可证、版权信息及其他要求的材料。本项目自身代码采用 GNU GPL v3 or later，根目录 `LICENSE` 是完整许可证文本。

原始测试数据的来源 URL、哈希和单位保存在 `testdata/sources.json`，来自 3MF Consortium、Assimp、ad-si/stl-models、Ghostkeeper/SlicerTestModels、CadQuery、Gmsh 和 dsh-stl-viewer。`testdata/regression` 保存用于验证已知几何关系的回归夹具。
