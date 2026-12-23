package domain

// Variable reference kinds.
const (
	// RefReference means the variable is read (code, ${VAR} in config).
	RefReference = "reference"
	// RefDefinition means the variable is given a value (dotenv, compose environment).
	RefDefinition = "definition"
)

// VarRef is a single raw discovery of a variable by an analyzer.
type VarRef struct {
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	Method     string  `json:"method"`
	File       string  `json:"file"` // relative to project root, slash separated
	Line       int     `json:"line"`
	Column     int     `json:"column"`
	Snippet    string  `json:"snippet"`
	Service    string  `json:"service,omitempty"`
	Value      *string `json:"value,omitempty"` // definitions only; never stored for secret-looking names
	HasValue   bool    `json:"hasValue,omitempty"`
	HasDefault bool    `json:"hasDefault,omitempty"`
}

// DetectedService is a service suggested by an analyzer.
type DetectedService struct {
	Name       string   `json:"name"`
	Language   string   `json:"language"`
	WorkDir    string   `json:"workDir"` // relative to project root
	Command    string   `json:"command"`
	Args       []string `json:"args"`
	EntryPoint string   `json:"entryPoint"`
	Port       *int     `json:"port,omitempty"`
	HealthPath string   `json:"healthPath,omitempty"`
	PortVars   []string `json:"portVars,omitempty"`
	PortEnv    string   `json:"portEnv,omitempty"` // env var controlling the port
}

// DetectedDependency is an external dependency suggested by an analyzer.
type DetectedDependency struct {
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	StartCommand string `json:"startCommand,omitempty"`
	Evidence     string `json:"evidence"`
}

// Analysis is the merged result of analyzing a project tree.
type Analysis struct {
	Stack        []StackItem          `json:"stack"`
	ConfigFiles  []ConfigFile         `json:"configFiles"`
	Services     []DetectedService    `json:"services"`
	Dependencies []DetectedDependency `json:"dependencies"`
	Refs         []VarRef             `json:"refs"`
	// Dynamic lists env accesses whose variable name cannot be determined
	// statically (os.Environ, os.Getenv(variable)).
	Dynamic  []Usage  `json:"dynamic"`
	Warnings []string `json:"warnings"`
}
