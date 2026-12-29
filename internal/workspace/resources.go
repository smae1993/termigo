package workspace

import "errors"

type ResourceTable struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

type resourceSpec struct {
	command string
	columns []string
	keys    []string
}

func specFor(kind string) (resourceSpec, error) {
	switch kind {
	case "images":
		return resourceSpec{"docker image ls --no-trunc --format json", []string{"Repository", "Tag", "ID", "Size", "Created"}, []string{"Repository", "Tag", "ID", "Size", "CreatedSince"}}, nil
	case "networks":
		return resourceSpec{"docker network ls --no-trunc --format json", []string{"Name", "ID", "Driver", "Scope"}, []string{"Name", "ID", "Driver", "Scope"}}, nil
	case "volumes":
		return resourceSpec{"docker volume ls --format json", []string{"Name", "Driver", "Scope", "Mountpoint"}, []string{"Name", "Driver", "Scope", "Mountpoint"}}, nil
	case "stats":
		return resourceSpec{"docker stats --no-stream --no-trunc --format json", []string{"Container", "CPU", "Memory", "Memory %", "Network I/O", "Block I/O", "PIDs"}, []string{"Name", "CPUPerc", "MemUsage", "MemPerc", "NetIO", "BlockIO", "PIDs"}}, nil
	default:
		return resourceSpec{}, errors.New("unsupported resource type")
	}
}

func makeResourceTable(spec resourceSpec, raw string) (ResourceTable, error) {
	items, err := decodeRows[map[string]string](raw)
	if err != nil {
		return ResourceTable{}, err
	}
	result := ResourceTable{Columns: spec.columns, Rows: [][]string{}}
	for _, item := range items {
		row := make([]string, 0, len(spec.keys))
		for _, key := range spec.keys {
			row = append(row, item[key])
		}
		result.Rows = append(result.Rows, row)
	}
	return result, nil
}

func (s *Service) DockerResources(id, password, kind string) (ResourceTable, error) {
	spec, err := specFor(kind)
	if err != nil {
		return ResourceTable{}, err
	}
	raw, err := s.run(id, password, spec.command)
	if err != nil {
		return ResourceTable{}, err
	}
	return makeResourceTable(spec, raw)
}

func (s *Service) ProjectContainers(id, password, name string) ([]Container, error) {
	if !projectName.MatchString(name) {
		return nil, errors.New("invalid project name")
	}
	raw, err := s.run(id, password, "docker ps -a --no-trunc --format json --filter "+quote("label=com.docker.compose.project="+name))
	if err != nil {
		return nil, err
	}
	return decodeRows[Container](raw)
}
