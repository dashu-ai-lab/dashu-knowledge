#!/usr/bin/env python3
"""可复验的 Go 质量与分层静态门禁（04 规范 §5、设计 D10/D12）。

只检查新分层目录下的手写 Go，输出逐项统计；违规时以非零码退出。
不作为真实联验、结构冻结、生产放行或门禁提级证据。
"""

from __future__ import annotations

import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SCOPES = ("cmd/knowledge", "internal/domain", "internal/application",
          "internal/infrastructure", "internal/transport", "internal/platform",
          "internal/knowledge-access", "internal/context-access", "internal/integration")
MAX_COLUMNS = 120
MAX_FUNCTION_LINES = 80
MIN_CHINESE_RATIO = 0.30
MIN_TABLE_RUNS = 60
CHINESE = re.compile(r"[\u4e00-\u9fff]")
LAYER_RULES = {
    "internal/domain": (r"net/http|database/sql|pgx|internal/(transport|infrastructure)",),
    "internal/application": (r"internal/(transport|infrastructure)",),
    "internal/context-access": (r"database/sql|pgx|UPDATE\s+knowledge|INSERT\s+INTO\s+knowledge",),
    "internal/knowledge-access": (r"database/sql|pgx|internal/infrastructure",),
    "internal/platform": (r"internal/(application|domain|infrastructure)",),
}
# 只登记「作为取值出现」的禁用词；配置校验里拒绝演示值的判断不算装配。
PRODUCTION_FORBIDDEN = ("gomonkey", "example.com", "fixed-password", "demo-token", "mockToken")
# 装配分面必须显式分离；归档设计声明过的空分层目录不得残留。
ASSEMBLY_FACET_TOKENS = ("func productionPorts", "func isolatedPorts", "func assemblyPorts",
                         "modeProduction", "modeIsolated", "validateProduction", "validateRole")
EMPTY_LAYER_DIRS = ("internal/transport", "internal/infrastructure/postgres")


def go_files() -> list[Path]:
    return sorted(p for scope in SCOPES for p in (ROOT / scope).rglob("*.go"))


def check_gofmt(files: list[Path]) -> list[str]:
    out = subprocess.run(["gofmt", "-l", *map(str, files)], capture_output=True, text=True, check=False)
    return [f"gofmt: {line}" for line in out.stdout.splitlines() if line]


def check_functions(path: Path, lines: list[str], stats: dict[str, int]) -> list[str]:
    issues: list[str] = []
    start: int | None = None
    depth = 0
    for number, line in enumerate(lines, 1):
        if re.match(r"^func\s", line):
            start, depth = number, line.count("{") - line.count("}")
        elif start is not None:
            depth += line.count("{") - line.count("}")
            if depth <= 0:
                length = number - start + 1
                stats["max_function_lines"] = max(stats["max_function_lines"], length)
                if length > MAX_FUNCTION_LINES:
                    issues.append(f"{path.relative_to(ROOT)}:{start} function lines={length}")
                start = None
    return issues


def check_lines(files: list[Path]) -> tuple[list[str], dict[str, int]]:
    issues: list[str] = []
    stats = {"files": len(files), "lines": 0, "comments": 0, "chinese_comments": 0,
             "functions": 0, "max_function_lines": 0}
    for path in files:
        lines = path.read_text(encoding="utf-8").splitlines()
        stats["lines"] += len(lines)
        for number, line in enumerate(lines, 1):
            if len(line) > MAX_COLUMNS:
                issues.append(f"{path.relative_to(ROOT)}:{number} columns={len(line)}")
            if line.strip().startswith("//"):
                stats["comments"] += 1
                if CHINESE.search(line):
                    stats["chinese_comments"] += 1
        stats["functions"] += len([line for line in lines if re.match(r"^func\s", line)])
        issues.extend(check_functions(path, lines, stats))
    return issues, stats


def check_named_constants(files: list[Path]) -> list[str]:
    """业务常值须在 const 声明确名；const 块之外的多位数字字面视为违规。"""
    issues: list[str] = []
    literal = re.compile(r"(?<![\w.])\d{3,}(?![\w.])")
    for path in files:
        if path.name.endswith("_test.go"):
            continue
        in_const = False
        for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
            code = line.split("//", 1)[0]
            stripped = code.strip()
            if stripped.startswith(("const (", "const\t(", "var (", "var\t(")):
                in_const = True
            elif in_const and stripped == ")":
                in_const = False
            if in_const or not stripped or stripped.startswith("//"):
                continue
            if literal.search(code):
                issues.append(f"{path.relative_to(ROOT)}:{number} unnamed business constant")
    return issues


def check_layers(files: list[Path]) -> list[str]:
    issues: list[str] = []
    for path in files:
        rel = path.relative_to(ROOT).as_posix()
        # 静态断言夹具会登记禁用词表，真实依赖由 go build/go vet 复核。
        if path.name.endswith("_test.go"):
            continue
        text = path.read_text(encoding="utf-8")
        for scope, rules in LAYER_RULES.items():
            if not rel.startswith(scope + "/"):
                continue
            for rule in rules:
                if re.search(rule, text):
                    issues.append(f"{rel}: forbidden dependency /{rule}/")
    return issues


def check_decode_ownership(files: list[Path]) -> list[str]:
    """协议形状解析归 platform，领域层只保留取值规则与状态不变量。"""
    issues: list[str] = []
    decoder = ROOT / "internal/platform/decode.go"
    if not decoder.exists() or "func ScanShape" not in decoder.read_text(encoding="utf-8"):
        issues.append("internal/platform/decode.go: missing ScanShape")
    for path in files:
        rel = path.relative_to(ROOT).as_posix()
        if not rel.startswith("internal/domain/") or path.name.endswith("_test.go"):
            continue
        text = path.read_text(encoding="utf-8")
        for token in ("func scanShape", "func DecodeStrict"):
            if token in text:
                issues.append(f"{rel}: shape parsing leaked into domain /{token}/")
    return issues


def check_error_contract(files: list[Path]) -> list[str]:
    """异常返回必须同时带错误码与错误描述，失败信封只由 WriteFault 输出。"""
    issues: list[str] = []
    entry = ROOT / "internal/platform/http.go"
    text = entry.read_text(encoding="utf-8") if entry.exists() else ""
    for token in ("func WriteFault", "f.Message()", "Envelope{Code: code, Message: text, Data: data}"):
        if token not in text:
            issues.append(f"internal/platform/http.go: missing {token}")
    fault = ROOT / "internal/platform/specconst/const.go"
    if not fault.exists() or "strconv.Itoa(int(f))" not in fault.read_text(encoding="utf-8"):
        issues.append("internal/platform/specconst/const.go: Fault.Error() missing code prefix")
    store = ROOT / "internal/infrastructure/contextstore/store.go"
    if not store.exists() or "func storeFault" not in store.read_text(encoding="utf-8"):
        issues.append("internal/infrastructure/contextstore/store.go: missing storeFault")
    middleware = ROOT / "internal/platform/middleware.go"
    if not middleware.exists() or "func LogStep" not in middleware.read_text(encoding="utf-8"):
        issues.append("internal/platform/middleware.go: missing LogStep")
    if "func ConfigureLog" not in middleware.read_text(encoding="utf-8"):
        issues.append("internal/platform/middleware.go: missing ConfigureLog")
    if "slog.NewTextHandler" not in middleware.read_text(encoding="utf-8"):
        issues.append("internal/platform/middleware.go: log output is not readable text")
    for path in files:
        rel = path.relative_to(ROOT).as_posix()
        if path.name.endswith("_test.go"):
            continue
        code = "\n".join(line for line in path.read_text(encoding="utf-8").splitlines()
                         if not line.strip().startswith("//"))
        for token in ("errors.New(", "http.Error("):
            if token in code:
                issues.append(f"{rel}: error without fault code /{token}/")
        if re.search(r'fmt\.Errorf\("(?!%w)', code):
            issues.append(f"{rel}: fmt.Errorf without fault code wrapping")
        if "return json.Marshal(" in code:
            issues.append(f"{rel}: serialization error returned without fault code")
        if "json.NewEncoder(w)" in code and rel != "internal/platform/http.go":
            issues.append(f"{rel}: response envelope bypasses WriteFault")
    return issues


def check_production_assembly(files: list[Path]) -> list[str]:
    """生产入口不得含 Mock/演示数据/固定凭据，且不得注册公开 /api/v2。"""
    issues: list[str] = []
    for path in files:
        rel = path.relative_to(ROOT).as_posix()
        if not rel.startswith("cmd/") or path.name.endswith("_test.go"):
            continue
        text = path.read_text(encoding="utf-8")
        code = "\n".join(line for line in text.splitlines() if not line.strip().startswith("//"))
        for token in PRODUCTION_FORBIDDEN:
            if token in code:
                issues.append(f"{rel}: production assembly contains {token}")
        if "/api/v2" in code:
            issues.append(f"{rel}: public /api/v2 route")
    entry = ROOT / "cmd/knowledge/main.go"
    if entry.exists() and entry.read_text(encoding="utf-8").count("ListenAndServe") != 1:
        issues.append("cmd/knowledge/main.go: not a single listener")
    return issues


def check_assembly_facets() -> list[str]:
    """production 与隔离降级分面须显式分离，权威坐标只由配置注入。"""
    issues: list[str] = []
    routes = ROOT / "cmd/knowledge/routes.go"
    config = ROOT / "cmd/knowledge/config.go"
    text = routes.read_text(encoding="utf-8") + config.read_text(encoding="utf-8")
    for token in ASSEMBLY_FACET_TOKENS:
        if token not in text:
            issues.append(f"cmd/knowledge: missing assembly facet /{token}/")
    for rel in EMPTY_LAYER_DIRS:
        directory = ROOT / rel
        if directory.is_dir() and not any(directory.rglob("*.go")):
            issues.append(f"{rel}: empty layer directory")
    gates = ROOT / "internal/platform/gates.go"
    if not gates.exists() or "GatePending" not in gates.read_text(encoding="utf-8"):
        issues.append("internal/platform/gates.go: missing GATE_PENDING register")
    return issues


def check_table_driven(files: list[Path]) -> list[str]:
    """反例须以表驱动 t.Run 展开，禁用运行时打桩，且覆盖量不低于登记基线。"""
    issues: list[str] = []
    runs = 0
    for path in files:
        rel = path.relative_to(ROOT).as_posix()
        text = path.read_text(encoding="utf-8")
        runs += text.count("t.Run(")
        # 静态断言夹具会登记禁用词表，只拦真实打桩依赖。
        for line in text.splitlines():
            if "gomonkey" in line and '"gomonkey"' not in line and not line.strip().startswith("//"):
                issues.append(f"{rel}: runtime monkey patching forbidden")
        if "for _, c := range cases" in text and "t.Run(" not in text:
            issues.append(f"{rel}: cases loop without table-driven t.Run")
    if runs < MIN_TABLE_RUNS:
        issues.append(f"table-driven t.Run count={runs} below {MIN_TABLE_RUNS}")
    return issues


def main() -> int:
    files = go_files()
    issues = check_gofmt(files)
    line_issues, stats = check_lines(files)
    issues += line_issues + check_layers(files) + check_named_constants(files)
    issues += check_production_assembly(files) + check_decode_ownership(files)
    issues += check_error_contract(files) + check_assembly_facets() + check_table_driven(files)
    ratio = stats["chinese_comments"] / stats["comments"] if stats["comments"] else 0.0
    print("Go 质量统计（新分层）")
    for key in ("files", "lines", "comments", "chinese_comments", "functions", "max_function_lines"):
        print(f"  {key}: {stats[key]}")
    print(f"  chinese_comment_ratio: {ratio:.3f} (min {MIN_CHINESE_RATIO:.2f})")
    print(f"  max_columns: {MAX_COLUMNS}, max_function_lines: {MAX_FUNCTION_LINES}")
    if ratio < MIN_CHINESE_RATIO:
        issues.append(f"chinese_comment_ratio={ratio:.3f} below {MIN_CHINESE_RATIO:.2f}")
    print(f"  violations: {len(issues)}")
    for issue in issues:
        print("  -", issue)
    return 1 if issues else 0


if __name__ == "__main__":
    sys.exit(main())
