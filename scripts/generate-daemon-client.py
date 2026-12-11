"""Generate typed native-client adapters from the existing service contracts."""
from pathlib import Path
import re

root = Path(__file__).resolve().parent.parent
sources = [p.read_text(encoding="utf-8") for p in (root / "internal/app").glob("*.go") if not p.name.endswith("_test.go")]
types = set(re.findall(r"^type (\w+) ", "\n".join(sources), re.M))
services = ["HostService", "ManagerService", "SettingsService", "StorageService", "PetSettingsService", "DiagnosticsService", "AutomationService", "MacPermissionService"]
imports = {"context": "context", "app": "github.com/local/dsh-work/internal/app", "daemon": "github.com/local/dsh-work/internal/daemon"}
mutating_pet_methods = {
    "SetPetHitRegions", "PetGesture", "OpenPetActivity", "SetPetReducedMotion",
    "RefreshPetCatalog", "PreviewPet", "SelectPet", "SetPetAlwaysOnTop",
    "SetPetVisibility", "SetPetSize", "ClearPetSelection",
}
for source in sources:
    for path in re.findall(r'"(github.com/local/dsh-work/internal/[^"\n]+)"', source):
        imports[path.rsplit("/", 1)[-1]] = path

def qualify(text):
    return re.sub(r"(?<![\w.])\b(" + "|".join(sorted(types, key=len, reverse=True)) + r")\b", r"app.\1", text)

for service in services:
    methods = []
    for source in sources:
        for m in re.finditer(r"func \(s \*" + service + r"\) ([A-Z]\w*)\((ctx context.Context[^)]*)\) ([^{\n]+) \{", source):
            name, params, result = m.groups()
            if service == "HostService" and name == "RequestQuit":
                continue
            remote_name = "RequestQuit" if service == "HostService" and name == "Quit" else name
            args = []
            for param in params.split(",")[1:]:
                args.append(param.strip().split()[0])
            results = [part.strip().split()[-1] for part in result.strip("()").split(",")]
            output = results[0] if results[0] != "error" else None
            qualified_output = qualify(output) if output else None
            has_error = results[-1] == "error"
            if service == "PetSettingsService" and name in mutating_pet_methods:
                imports["lifecycle"] = "github.com/local/dsh-work/internal/lifecycle"
                body = "\tif s.Local != nil {\n"
                body += "\t\tif err := s.localMaintenanceFailure(); err != nil {\n"
                body += "\t\t\treturn " + ((qualified_output + "{}, " if output else "") + "err") + "\n"
                body += "\t\t}\n"
                body += "\t\treturn s.Local." + name + "(ctx" + (", " + ", ".join(args) if args else "") + ")\n"
                body += "\t}\n"
            else:
                body = "\tif s.Local != nil { return s.Local." + remote_name + "(ctx" + (", " + ", ".join(args) if args else "") + ") }\n"
            if output:
                body += "\tvar value " + qualify(output) + "\n"
            body += '\terr := call(ctx, s.Client, "' + service + '", "' + remote_name + '", []any{' + ", ".join(args) + "}, " + ("&value" if output else "nil") + ")\n"
            if not has_error:
                body += "\tif err != nil { panic(err) }\n\treturn value\n"
            else:
                body += "\treturn " + ("value, " if output else "") + "err\n"
            methods.append("func (s *" + service + ") " + name + "(" + qualify(params) + ") " + qualify(result) + " {\n" + body + "}\n")
    struct = "type " + service + " struct { Client *daemon.Client; Local *app." + service
    if service == "HostService":
        struct += "; LocalUpdateState func() daemon.UpdateSnapshot"
    if service == "PetSettingsService":
        struct += "; Maintenance func() bool"
    struct += " }\n\n"
    helper = ""
    if service == "PetSettingsService":
        helper = "func (s *PetSettingsService) localMaintenanceFailure() error {\n" \
            + "\tif s.Maintenance == nil || !s.Maintenance() { return nil }\n" \
            + "\treturn lifecycle.Failure{Code: lifecycle.ErrorManagerOperationBusy, Summary: \"DSH Work is being updated.\", Retryable: true, CorrelationID: lifecycle.NewCorrelationID(), Detail: \"Wait for the installer to finish, then retry the Pet action.\"}\n" \
            + "}\n\n"
    if service == "HostService":
        imports["errors"] = "errors"
        methods.append(
            "func (s *HostService) GetUpdateState(ctx context.Context) (daemon.UpdateSnapshot, error) {\n"
            "\tif s.LocalUpdateState == nil { return daemon.UpdateSnapshot{}, errors.New(\"update state unavailable\") }\n"
            "\treturn s.LocalUpdateState(), nil\n"
            "}\n\n"
            "func (s *HostService) UpdateAction(ctx context.Context, action daemon.UpdateAction) (daemon.UpdateSnapshot, error) {\n"
            "\tif s.Local != nil { return daemon.UpdateSnapshot{}, errors.New(\"background update controls unavailable\") }\n"
            "\tvar value daemon.UpdateSnapshot\n"
            "\terr := call(ctx, s.Client, \"HostService\", \"UpdateAction\", []any{action}, &value)\n"
            "\treturn value, err\n"
            "}\n"
        )
    body = struct + helper + "\n".join(methods)
    used = {key: value for key, value in imports.items() if re.search(r"\b" + key + r"\.", body)}
    text = "// Code generated by scripts/generate-daemon-client.py; DO NOT EDIT.\npackage desktopclient\n\nimport (\n" + "".join('\t"' + path + '"\n' for path in used.values()) + ")\n\n" + body
    (root / "internal/desktopclient" / (service.lower() + ".go")).write_text(text, encoding="utf-8")
