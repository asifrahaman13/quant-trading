import { NextRequest, NextResponse } from 'next/server';

const CHART_SERVER_URL = process.env.NEXT_PUBLIC_CHART_SERVER_URL || 'http://localhost:8081';

export async function GET(_request: NextRequest) {
  try {
    // Call the consolidated chart server (now handling service operations too)
    const response = await fetch(`${CHART_SERVER_URL}/api/services/execution/control`, {
      method: 'GET',
      headers: {
        'Content-Type': 'application/json',
      },
    });

    if (!response.ok) {
      throw new Error(`Chart server responded with status: ${response.status}`);
    }

    const result = await response.json();
    return NextResponse.json(result);

  } catch (error) {
    console.error('Failed to call chart server:', error);
    return NextResponse.json(
      { 
        status: 'unknown',
        running: false,
        message: `Failed to connect to chart server at ${CHART_SERVER_URL}. Make sure it's running.` 
      }, 
      { status: 500 }
    );
  }
}

export async function POST(request: NextRequest) {
  try {
    const body = await request.json();
    
    // Call the consolidated chart server (now handling service operations too)
    const response = await fetch(`${CHART_SERVER_URL}/api/services/execution/control`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(body),
    });

    if (!response.ok) {
      throw new Error(`Chart server responded with status: ${response.status}`);
    }

    const result = await response.json();
    return NextResponse.json(result);

  } catch (error) {
    console.error('Failed to call chart server:', error);
    return NextResponse.json(
      { 
        success: false, 
        message: `Failed to connect to chart server at ${CHART_SERVER_URL}. Make sure it's running.` 
      }, 
      { status: 500 }
    );
  }
}