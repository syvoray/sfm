Files in this directory are mounted read-only at /etc/sfm in the server and worker containers.
Put the optional AI bootstrap file here (SFM_AI_BOOTSTRAP_FILE=/etc/sfm/<file>; format:
docs/ai/bootstrap.md, examples: docs/ai/examples/), and the variables it names, one VAR=value per
line, in ai.env, which the server and the worker read. See docs/hosting/ai-recipes.md. Everything
here except this README is ignored by git, because these files can hold provider keys.
