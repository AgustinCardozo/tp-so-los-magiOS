package models

type Config struct{
	IpMemory string `json:"ip_memory"`
	PortMemory int `json:"port_memory"`
	IpKernel string `json:"ip_kernel"`
	PortKernel int `json:"port_kernel"`
	SchedulerAlgorithm string `json:"scheduler_algorithm"`
	ReadyIngressAlgorithm string `json:"ready_ingress_algorithm"`
	Alpha string `json:"alpha"`
	SuspensionTime int `json:"suspension_time"`
	LogLevel string `json:"log_level"`
}

var ConfigKernel *Config

type IoModule struct{
	Name string `json:"name"`
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

var ConnectedIOs = make(map[string]IoModule)

type CPUInfo struct {
	ID   string
	IP   string
	Port int
}

var ConnectedCPUs = make(map[string]CPUInfo)