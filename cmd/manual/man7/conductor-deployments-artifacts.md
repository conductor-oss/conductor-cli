% "CONDUCTOR-DEPLOYMENTS-ARTIFACTS" "7" "2026-10-26" "Conductor CLI" "Conductor Manual"

# NAME

conductor-deployments-artifacts \- package applications for Foundry

# DESCRIPTION

These commands are experimental. Supply **--foundry-url URL** or **FOUNDRY_URL**.

**--archive** is optional and defaults to **app.zip** in the current directory
(or the directory selected by **--directory**). Use **--archive -** to read stdin.

Upload a nonempty project ZIP containing your application. The CLI uploads the
ZIP unchanged. Foundry copies the selected payload into an image and configures
startup. Image preparation does not build application code, run installers, or
resolve dependencies. Python applications can supply their own startup command
that installs packages before launching the application.

The upload limit is 256 MiB and 10,000 ZIP entries. Put an optional
**build-spec.yaml**, **build-spec.yml**, or **build-spec.json** at the ZIP root;
include only one. Keep JARs, PEX files, zipapps, and other application archives
inside this outer ZIP.

**conductor deployments create** uploads, prepares an Artifact, and creates a sandbox.
**conductor deployments artifact upload** only stores the ZIP and returns its upload ID, file
name, size, and SHA-256. Upload success does not establish image preparation or
application startup success.

# DEPLOYMENT

Select an existing workspace with **--target** or **--workspace-id** when using
**conductor deployments create**. Worker authentication defaults to **none**. Use
**--worker-auth managed** and supply task definition names with
**--task-def-names** to have Foundry provision Conductor credentials for those
tasks.

**--worker-auth none**, including the default, creates a **TOOL** deployment.
Private tools must serve HTTP on port 8080 with a successful **/health** response.
With public ingress enabled, Foundry instead checks TCP readiness on the selected ingress port.
**--worker-auth managed** creates a **WORKER** deployment. Supplying task names
alone does not select the deployment kind. Listing and name lookup include both kinds.

Deployment waits for artifact preparation, then returns after deployment
acceptance by default. **--wait** also waits for rollout.
See **conductor-deployments-configuration(7)** for workspace selection and Foundry authentication.

# PUBLIC HTTP INGRESS

Ingress is supported on configured Kubernetes destinations. Enable it with
**--ingress --ingress-port 8080**. The application must listen on that port.
The resulting route is public and has no Foundry authentication. The application
owner is responsible for any authentication the service needs.

Omitting **--ingress** sends no ingress option. Foundry uses explicit build-spec
ingress first, then API ingress, and otherwise creates no ingress.
**--ingress=false** prevents ingress even when the build spec enables it.
**--ingress-port** requires **--ingress**; its default is **8080**.

```sh
conductor deployments create --name web --archive app.zip --target default --ingress --ingress-port 8080
conductor deployments create --name private --archive app.zip --target default --ingress=false
```

Alternatively, include this in **build-spec.yaml**:

```yaml
version: 1
ingress:
  enabled: true
  port: 8080
```

The host is **deployment-<deployment UUID>.<destination ingress domain>**.
Build-spec **ports** alone never enables ingress. MicroVM ingress is not supported.

# JVM

Build an executable fat JAR containing the application and all runtime
dependencies, with a **Main-Class** entry in its manifest. A thin JAR that
requires external libraries is incomplete. Foundry can identify one runnable
JAR without a build spec.

```sh
zip app.zip app.jar
conductor deployments create --name demo --archive app.zip --target default
```

To select a JAR explicitly, include this **build-spec.yaml** alongside it:

```yaml
version: 1
runtime: jvm
artifact: app.jar
```

# PYTHON SOURCE AND PREPARED DIRECTORIES

Foundry supports CPython applications. A selected directory with a root
`__main__.py` or `__main__.pyc` uses that main module. Otherwise, a single obvious
script or executable archive can supply startup. Ambiguous payloads need **main**
or **entrypoint**. For a worker, the application must remain running.

```sh
zip single-file.zip worker.py
zip -r source-dir.zip worker/
```

To select `worker/__main__.py` explicitly:

```yaml
version: 1
runtime: python
artifact: worker/
main: __main__.py
args: ["--queue", "orders"]
```

The selected directory's contents appear under **/app** by default: this example
runs **/app/__main__.py**. A selected file retains its basename. Files outside the
selected payload are not automatically copied as application dependencies.
Use **artifact: ./** when startup needs files from several upload directories.

Prepared dependencies must be importable by the chosen interpreter. Foundry uses
normal Python import behavior; it does not activate virtual environments, add
site directories, or process arbitrary `.pth` files for you. Preserve an existing
bootstrap that sets up those paths. Do not copy a development virtual environment
and assume it is portable across machines.

# PEX

Place an executable ZIP-layout PEX inside the project ZIP. Foundry preserves its
bytes and invokes it through the Python interpreter, allowing the PEX bootstrap
to select and load its packaged dependencies. Foundry does not interpret PEX
dependency metadata or complete a partially prepared application.

```sh
zip app.zip app.pex
conductor deployments create --name demo --archive app.zip --target default
```

A unique executable archive can be inferred. To select it explicitly:

```yaml
version: 1
runtime: python
artifact: app.pex
```

The archive needs a root `__main__.py` or `__main__.pyc` and a configured
application entry point. Include compatible dependencies when producing the PEX.
Other PEX layouts need an appropriate application directory and explicit startup;
a filename alone does not establish that an archive is executable.

Recognized PEX archives default to **PEX_ROOT=/tmp/foundry-pex**. Set **PEX_ROOT**
in build-spec **env** if the bootstrap requires another writable location.
Interpreter constraints, extraction, native imports, and cache behavior belong
to the PEX bootstrap. Test the prepared PEX with the destination runtime.

# SHIV

Place the completed Shiv `.pyz` inside the project ZIP. Foundry keeps the archive
intact and runs its bootstrap through Python. The bootstrap extracts dependencies
before running the application's configured entry point, including native
extensions that cannot be imported directly from a ZIP.

```sh
zip app.zip app.pyz
```

An explicit selection is:

```yaml
version: 1
runtime: python
artifact: app.pyz
```

Recognized Shiv archives default to **SHIV_ROOT=/tmp/foundry-shiv**. The workload
user must be able to write to the extraction/cache directory. Build-spec **env**
can override **SHIV_ROOT**. Include all required packages when preparing the Shiv
archive and match the destination's interpreter and native-library requirements.

# ZIPAPP

A plain zipapp (`.pyz` or `.pyzw`) needs a root `__main__.py` or `__main__.pyc`
and code that can run with the destination interpreter. Put it inside a project
ZIP and select it with **artifact: app.pyz**, as in the Shiv example. Foundry
preserves executable ZIP bytes even when the filename has another extension.

A standard-library application or a ZIP with already importable pure-Python
packages can run directly. Creating a zipapp does not resolve or install missing
dependencies. Python cannot load native extensions directly from ZIP members;
use a bootstrap that extracts them, a prepared filesystem tree, or a startup
installation. Foundry does not add an extraction bootstrap to a plain zipapp.

# APPLICATION ARCHIVES

A selected ordinary ZIP or TAR application container is extracted once and copied
into the image. Common compressed TAR forms include `.tar.gz`, `.tar.bz2`,
`.tar.xz`, and `.tar.zst`. Directory wrappers are preserved; embedded archives and
wheels are not recursively expanded. An executable ZIP with a root main module
is kept intact instead. Wheels are kept opaque even if they contain a main module.

For an archive containing `worker/main.py` and `worker/lib/`:

```yaml
version: 1
runtime: python
artifact: source.tar.gz
main: worker/main.py
```

The resulting entry script is **/app/worker/main.py**. Put **source.tar.gz** and
**build-spec.yaml** in the outer project ZIP. Selected archives are subject to
path, link, duplicate-member, entry-count, expanded-size, and expansion-ratio
validation. The normalized upload-root name **.foundry-python** is reserved.

# WHEELHOUSES

A wheelhouse supplies package files; it is not an installed application. Foundry
copies all selected wheels unchanged. It does not choose compatible wheels,
resolve extras or dependencies, generate console scripts, or install packages.
A wheel or wheelhouse without an identifiable application bootstrap requires an
explicit **entrypoint** that installs packages and launches the application.

For example, prepare this layout and select the whole upload:

```text
build-spec.yaml
start.sh
worker.py
requirements.txt
wheels/
  ... application and dependency wheels ...
```

```yaml
version: 1
runtime: python
artifact: ./
entrypoint: [/bin/sh, /app/start.sh]
args: ["--queue", "orders"]
```

Use the following **start.sh** for a requirements file whose dependencies are
available in **wheels/**:

```sh
set -eu
app_venv=$(mktemp -d /tmp/app-venv.XXXXXX)
python3 -m venv "$app_venv"
"$app_venv/bin/python" -m pip install --no-index \
  --find-links=/app/wheels -r /app/requirements.txt
exec "$app_venv/bin/python" /app/worker.py "$@"
```

Create the outer ZIP from that directory:

```sh
zip -r app.zip build-spec.yaml start.sh worker.py requirements.txt wheels/
```

This installs into writable storage as the workload user. For a packaged
application, replace the final command with its installed module or console
script, for example `exec "$app_venv/bin/python" -m my_app "$@"`.
Select **artifact: ./** to retain **/app/wheels/**; selecting **artifact: wheels/**
places the wheels directly under **/app**, without sibling startup files.

Supply wheels for the destination CPython version, Linux platform, and
architecture, including all transitive requirements. Source distributions may
also require build tools and build dependencies at startup. pip performs package
selection and dependency resolution; Foundry does not certify them at upload.

**--no-index** disables package indexes; **--find-links** names local candidates.
Without **--no-index**, pip considers configured indexes as well as the local
files, without preferring the local directory. Explicit remote URL requirements
can still access the network with **--no-index**. To keep installation offline,
use local requirements and supply all required distributions and build inputs.

# PIP INSTALL DEFERRED TO RUNTIME

Uploading **requirements.txt**, **pyproject.toml**, or a lockfile does not request
installation. An explicit customer startup command must invoke the installer and
then start the application. Installation runs when the workload starts, after
image preparation. Each new workload needs its own usable installation and
cache; do not depend on a cache from an earlier instance.

For **requirements.txt**, use the wheelhouse layout and build spec above without
**wheels/**, and replace **start.sh** with:

```sh
set -eu
app_venv=$(mktemp -d /tmp/app-venv.XXXXXX)
python3 -m venv "$app_venv"
"$app_venv/bin/python" -m pip install -r /app/requirements.txt
exec "$app_venv/bin/python" /app/worker.py "$@"
```

This uses pip's configured package sources. The destination must permit the
required network access; an entrypoint does not grant connectivity. Arrange
private-index access with the destination operator; keep credentials out of the
project ZIP and build-spec environment. Version pins and pip hash checks can
constrain downloaded inputs; retain the application's requirements and options.

For a project with **pyproject.toml**, put the project under **project/** and
include that directory and **start.sh** in the ZIP. Use the same build spec with
an appropriate **args** list. A build backend may write into the source tree, so
copy the project to writable storage before installation:

```sh
set -eu
app_venv=$(mktemp -d /tmp/app-venv.XXXXXX)
app_source=$(mktemp -d /tmp/app-source.XXXXXX)
python3 -m venv "$app_venv"
cp -R /app/project/. "$app_source/"
"$app_venv/bin/python" -m pip install "$app_source"
exec "$app_venv/bin/python" -m my_app "$@"
```

Replace **my_app** with the installed application's module. pip invokes the
project's build backend; required compilers, headers, libraries, and build
packages must be available. Foundry does not supply them based on project
metadata. Preparing dependencies before upload avoids these startup operations.

The standard Python base includes pip; an operator's replacement base may differ.
Installer failures, unavailable indexes, and missing build tools fail application
startup even when image preparation succeeded. The scripts use **set -e** to stop
on installation failure and **exec** to pass process signals to the application.

# BUILD SPEC AND STARTUP

Version **1** is supported. Use one lowercase **build-spec.yaml**,
**build-spec.yml**, or **build-spec.json** at the project ZIP root. The fields are
shared across runtimes; there is no **python:** configuration block.

- **version**: Required integer **1**.
- **runtime**: Runtime identifier, such as **python** or **jvm**; inferred when
  unambiguous.
- **artifact**: File or directory relative to the upload root; inferred when
  unambiguous.
- **main**: Python startup file relative to the selected application tree.
- **entrypoint**: Command as an argv array; overrides inferred startup and **main**.
- **args**: Literal arguments appended to the entrypoint (image Cmd).
- **env**: String environment values embedded in the image.
- **ports**: Port strings such as **8080** or **9090/udp**; image metadata, not
  external routing.
- **labels**: String image labels.
- **user**: Container user name or ID.
- **workdir**: Absolute normalized working directory; Python payload files are
  copied here. Default **/app**.
- **platforms**: Target platforms, for example **[linux/arm64]**; default
  **[linux/amd64]**.

Partial specs are valid. For example, when the payload is unambiguous:

```yaml
version: 1
args: ["--port", "8080"]
env:
  LOG_LEVEL: info
```

With an explicit **runtime** and **entrypoint** or **main**, omitting **artifact**
selects the whole upload root. A runtime alone still requires payload inference.
Use an explicit **artifact** when unrelated files or multiple applications make
selection ambiguous.

**entrypoint** must be a list, such as **[python3, /app/start.py]**, with a nonblank
executable. It can name any executable present in the selected image. Foundry
does not check the base image for that executable. There is no implicit shell,
variable expansion, globbing, or interpretation of quote characters. Use
**[/bin/sh, /app/start.sh]** for a shell bootstrap, and forward **args** with
**"$@"** as shown above. Use paths matching **workdir** when changing it from
**/app**.

# RUNTIME COMPATIBILITY AND FAILURES

Match Python dependencies to the destination's CPython version, Linux
architecture, ABI, and available system libraries. Native extensions may need
shared libraries absent from the base image. Bytecode must match the interpreter;
packaging it as `.pyc` does not make it portable. Foundry does not validate imports,
dependency closure, wheel tags, or native compatibility during preparation.
Choose **platforms** for the deployment destination, which can differ from the
machine producing the archive.

The default Python workload user is **65532:65532**. Defaults include
**HOME=/tmp**, **PYTHONDONTWRITEBYTECODE=1**, and **PYTHONNOUSERSITE=1**.
Recognized executable archives receive the PEX or Shiv cache defaults described
above. Explicit build-spec environment values override these defaults. Use a
writable installation/cache location; **pip install --user** alone does not make
packages importable when the user site is disabled.

For preparation errors, check the selected payload, build-spec fields, archive
layout, and startup ambiguity. For startup errors, check the installer or
bootstrap output, import paths, filesystem permissions, interpreter constraints,
native libraries, and network access. A completed image build does not prove the
application will run. Use **conductor deployments status** and **conductor deployments runs get** to inspect the
sandbox and operation state; application output depends on the destination's
logging facilities.

# WORKER TASK DEFINITIONS

Supply the worker's task names with **--task-def-names** when using
**--worker-auth managed**. The option is optional for **--worker-auth none**.
Separate multiple names with commas or repeat the option. Do not include a
**worker-metadata.json** file in the ZIP.
For Foundry to provision Conductor credentials, add **--worker-auth managed**:

```sh
conductor deployments create --name demo --archive app.zip --target default --worker-auth managed --task-def-names hello_task
```

The task names must already exist in the configured worker service. Deploying
requires Foundry **EDITOR** workspace access or human tenant-admin access.
Worker credentials are separate from CLI authentication to Foundry.

# SEE ALSO

**conductor-deployments(1)**, **conductor-deployments-create(1)**, **conductor-deployments-artifact-upload(1)**,
**conductor-deployments-runs-get(1)**, **conductor-deployments-configuration(7)**
