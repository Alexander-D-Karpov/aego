"""Link a verified historical fixture to the engine being measured."""
import json
from pathlib import Path
import subprocess


def use_engine(work, project, root, env):
    module_path = 'go.akarpov.ru/aego'
    mod = project / 'go.mod'
    native = project / 'native/module.go'
    mod.write_text(mod.read_text().replace(' aego ', ' ' + module_path + ' '))
    native.write_text(native.read_text().replace('"aego/', '"' + module_path + '/'))
    subprocess.run(['go', 'work', 'init', str(root), str(project)], cwd=work, env=env, check=True)
    env['GOWORK'] = str(work / 'go.work')
    module = json.loads(subprocess.check_output(['go', 'list', '-m', '-json', module_path], cwd=project, env=env))
    if module.get('Path') != module_path or not module.get('Main') or Path(module.get('Dir', '')).resolve() != root:
        raise ValueError('historical workload is not using the current engine workspace')
