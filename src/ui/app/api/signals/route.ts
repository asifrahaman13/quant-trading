import { NextRequest, NextResponse } from 'next/server';

const CHART_SERVER_URL = process.env.NEXT_PUBLIC_CHART_SERVER_URL || 'http://localhost:8081';

export async function GET(request: NextRequest) {
  try {
    const { searchParams } = new URL(request.url);
    const limit = searchParams.get('limit') || '50';
    const offset = searchParams.get('offset') || '0';
    const symbol = searchParams.get('symbol') || '';
    const pattern = searchParams.get('pattern') || '';
    const direction = searchParams.get('direction') || '';
    const status = searchParams.get('status') || '';

    // Build query string for backend
    const params = new URLSearchParams({
      limit,
      offset,
    });
    
    if (symbol) params.append('symbol', symbol);
    if (pattern) params.append('pattern', pattern);
    if (direction) params.append('direction', direction);
    if (status) params.append('status', status);

    const response = await fetch(`${CHART_SERVER_URL}/api/signals?${params}`, {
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
    console.error('Failed to fetch signals:', error);
    return NextResponse.json(
      {
        success: false,
        message: `Failed to connect to chart server at ${CHART_SERVER_URL}. Make sure it's running.`,
        signals: [],
        total: 0
      },
      { status: 500 }
    );
  }
}