package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/gorilla/mux"
	"github.com/rs/cors"
)

type ServiceResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Output  string `json:"output,omitempty"`
}

type ExecutionStatusResponse struct {
	Status  string `json:"status"`
	Running bool   `json:"running"`
	PID     int    `json:"pid,omitempty"`
}

type ExecutionControlRequest struct {
	Action string `json:"action"` // "start" or "stop"
}

var executionCmd *exec.Cmd

func main() {
	// Get configuration from environment variables
	port := os.Getenv("SERVICE_CONTROL_SERVER_PORT")
	if port == "" {
		port = "8080" // Default port
	}
	
	// Get the project root directory
	projectRoot := os.Getenv("PROJECT_ROOT")
	if projectRoot == "" {
		// Try to get current working directory as fallback
		if cwd, err := os.Getwd(); err == nil {
			projectRoot = cwd
		} else {
			projectRoot = "/home/asifr/code/scalping/go-scalping"
		}
	}

	router := mux.NewRouter()

	// Service control endpoints
	router.HandleFunc("/api/services/direction/run", func(w http.ResponseWriter, r *http.Request) {
		runDirectionAnalysis(w, r, projectRoot)
	}).Methods("POST")
	router.HandleFunc("/api/services/liquidation/run", func(w http.ResponseWriter, r *http.Request) {
		runLiquidationAnalysis(w, r, projectRoot)
	}).Methods("POST")
	router.HandleFunc("/api/services/execution/control", func(w http.ResponseWriter, r *http.Request) {
		handleExecutionControl(w, r, projectRoot)
	}).Methods("GET", "POST")

	// Health check
	router.HandleFunc("/health", healthCheck).Methods("GET")

	// Setup CORS
	c := cors.New(cors.Options{
		AllowedOrigins: []string{"http://localhost:3000", "http://localhost:3001"},
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"*"},
	})

	handler := c.Handler(router)

	server := &http.Server{
		Addr:    ":" + port,
		Handler: handler,
	}

	// Graceful shutdown
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		<-sigChan

		log.Println("🛑 Shutting down service control server...")
		
		// Stop execution service if running
		if executionCmd != nil && executionCmd.Process != nil {
			log.Println("🛑 Stopping execution service...")
			executionCmd.Process.Signal(syscall.SIGTERM)
			time.Sleep(2 * time.Second)
			if executionCmd.Process != nil {
				executionCmd.Process.Kill()
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(ctx)
	}()

	log.Printf("🚀 Service Control Server starting on port :%s", port)
	log.Printf("📁 Project root: %s", projectRoot)
	log.Printf("📡 Available endpoints:")
	log.Printf("   POST /api/services/direction/run")
	log.Printf("   POST /api/services/liquidation/run")
	log.Printf("   GET/POST /api/services/execution/control")
	log.Printf("   GET /health")
	
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("❌ Server failed: %v", err)
	}
}

func healthCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "healthy",
		"time":   time.Now().Format(time.RFC3339),
	})
}

func runDirectionAnalysis(w http.ResponseWriter, r *http.Request, projectRoot string) {
	log.Printf("🎯 Starting direction analysis...")
	
	cmd := exec.Command("go", "run", "./cmd/service_a", "-once")
	cmd.Dir = projectRoot
	
	output, err := cmd.CombinedOutput()
	
	response := ServiceResponse{}
	
	if err != nil {
		log.Printf("❌ Direction analysis failed: %v", err)
		response.Success = false
		response.Message = fmt.Sprintf("Direction analysis failed: %v", err)
		response.Output = string(output)
	} else {
		log.Printf("✅ Direction analysis completed successfully")
		response.Success = true
		response.Message = "Direction analysis completed successfully"
		response.Output = string(output)
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func runLiquidationAnalysis(w http.ResponseWriter, r *http.Request, projectRoot string) {
	log.Printf("💧 Starting liquidation analysis...")
	
	cmd := exec.Command("go", "run", "./cmd/service_b", "-once")
	cmd.Dir = projectRoot
	
	output, err := cmd.CombinedOutput()
	
	response := ServiceResponse{}
	
	if err != nil {
		log.Printf("❌ Liquidation analysis failed: %v", err)
		response.Success = false
		response.Message = fmt.Sprintf("Liquidation analysis failed: %v", err)
		response.Output = string(output)
	} else {
		log.Printf("✅ Liquidation analysis completed successfully")
		response.Success = true
		response.Message = "Liquidation analysis completed successfully"
		response.Output = string(output)
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func handleExecutionControl(w http.ResponseWriter, r *http.Request, projectRoot string) {
	w.Header().Set("Content-Type", "application/json")
	
	if r.Method == "GET" {
		// Get status
		status := ExecutionStatusResponse{}
		
		if executionCmd != nil && executionCmd.Process != nil {
			// Check if process is still running
			if err := executionCmd.Process.Signal(syscall.Signal(0)); err == nil {
				status.Status = "running"
				status.Running = true
				status.PID = executionCmd.Process.Pid
			} else {
				status.Status = "stopped"
				status.Running = false
				executionCmd = nil
			}
		} else {
			status.Status = "stopped"
			status.Running = false
		}
		
		json.NewEncoder(w).Encode(status)
		return
	}
	
	if r.Method == "POST" {
		var req ExecutionControlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}
		
		response := ServiceResponse{}
		
		switch req.Action {
		case "start":
			if executionCmd != nil && executionCmd.Process != nil {
				response.Success = false
				response.Message = "Execution service is already running"
			} else {
				log.Printf("▶️ Starting execution service...")
				
				executionCmd = exec.Command("go", "run", "./cmd/service_c")
				executionCmd.Dir = projectRoot
				
				if err := executionCmd.Start(); err != nil {
					log.Printf("❌ Failed to start execution service: %v", err)
					response.Success = false
					response.Message = fmt.Sprintf("Failed to start execution service: %v", err)
					executionCmd = nil
				} else {
					log.Printf("✅ Execution service started (PID: %d)", executionCmd.Process.Pid)
					response.Success = true
					response.Message = "Execution service started successfully"
				}
			}
			
		case "stop":
			if executionCmd == nil || executionCmd.Process == nil {
				response.Success = false
				response.Message = "Execution service is not running"
			} else {
				log.Printf("⏹️ Stopping execution service...")
				
				// Graceful shutdown
				if err := executionCmd.Process.Signal(syscall.SIGTERM); err != nil {
					log.Printf("❌ Failed to send SIGTERM: %v", err)
					response.Success = false
					response.Message = fmt.Sprintf("Failed to stop execution service: %v", err)
				} else {
					// Wait for graceful shutdown
					time.Sleep(2 * time.Second)
					
					// Force kill if still running
					if err := executionCmd.Process.Signal(syscall.Signal(0)); err == nil {
						log.Printf("⚡ Force killing execution service...")
						executionCmd.Process.Kill()
					}
					
					log.Printf("✅ Execution service stopped")
					response.Success = true
					response.Message = "Execution service stopped successfully"
					executionCmd = nil
				}
			}
			
		default:
			response.Success = false
			response.Message = "Invalid action. Use 'start' or 'stop'"
		}
		
		json.NewEncoder(w).Encode(response)
		return
	}
}